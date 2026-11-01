package agent

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
)

// SolverModelID labels results produced by Solve in accounting and eval records.
const SolverModelID = "solver/nudge-v1"

// Solve is the deterministic counterpart of Propose: no LLM. For each fixable clearance target it tries small
// footprint moves around the offending items (smallest first, the parsed shortfall's direction first when
// known) and keeps the first move that real DRC shows clears the target without introducing any error. It uses
// the same proposal fork, budgets and presentation gate as the model loop, so a result is presented only
// under the same rule: real DRC of the exact serialized fork, no new errors, at least one target cleared.
// Ceilings.MaxDRCRuns bounds the search.
func (p *Proposer) Solve(ctx context.Context, base drc.Report, baseDocVersion uint64, targets []string) ProposalResult {
	r, accepted, early, cancel := p.start(ctx, base, baseDocVersion, targets)
	defer cancel()
	r.res.Model = SolverModelID
	if early != nil {
		early.Model = SolverModelID
		return *early
	}
	return r.loopAndClean(ctx, func(ctx context.Context) ProposalResult { return r.solve(ctx, accepted) })
}

func (r *run) solve(ctx context.Context, targets []string) ProposalResult {
	var kept []ops.Op
	var winRep *drc.Report
	var winText string
	solved := map[string]bool{}
	var stopErr error
	// Pass 1 tries only copper edits (narrowing, via sizing) on every target (one or two DRC runs each); pass 2 spends what is
	// left on blind footprint moves. A single pass would let a hopeless violation burn dozens of runs on
	// moves before the cheap fixes for the other violations were ever reached.
search:
	for _, pass := range []func(drc.Violation) []ops.Op{r.copperOnly, r.candidates} {
		for _, id := range targets {
			v := violationByID(r.base, id)
			if v == nil || solved[v.Fingerprint] {
				continue
			}
			// Candidates are sized from the kept edits only, never from a rejected trial left on the fork.
			if err := r.rebuild(kept); err != nil {
				return r.finish(OutcomeProposerFail, err.Error())
			}
			for _, cand := range pass(*v) {
				if err := r.meter.Iteration(); err != nil {
					stopErr = err
					break search
				}
				ok, err := r.try(ctx, kept, cand, v.Fingerprint)
				if err != nil {
					stopErr = err
					break search
				}
				if ok {
					kept = append(kept, cand)
					winRep, winText = r.checked, r.checkedText
					solved[v.Fingerprint] = true
					// One edit can clear several violations (shrinking a via that crowds many tracks); do
					// not stack redundant edits on the ones it already cleared.
					for _, c := range drc.Compare(r.base, *winRep).Cleared {
						solved[c.Fingerprint] = true
					}
					break
				}
			}
		}
	}
	if err := r.rebuild(kept); err != nil {
		return r.finish(OutcomeProposerFail, err.Error())
	}
	if winRep != nil {
		// the last trial may have been a rejected candidate; the kept ops already have a real report, and
		// conclude re-checks if the serialized text differs
		r.checked, r.checkedText = winRep, winText
	}
	return r.conclude(ctx, stopErr)
}

// try applies kept+cand on a fresh fork, runs real DRC, and reports whether the target cleared with no new errors.
func (r *run) try(ctx context.Context, kept []ops.Op, cand ops.Op, fp string) (bool, error) {
	if err := r.rebuild(append(append([]ops.Op(nil), kept...), cand)); err != nil {
		return false, nil // the op was refused by validation: not a candidate
	}
	d, err := r.check(ctx)
	if err != nil {
		var ce *budget.CeilingError
		if errors.As(err, &ce) {
			return false, err
		}
		return false, nil
	}
	t := r.tally(d)
	cleared := false
	for _, v := range d.Cleared {
		if v.Fingerprint == fp {
			cleared = true
		}
	}
	return cleared && t.introErr == 0, nil
}

// rebuild replaces the open proposal with a fresh one carrying exactly the given ops.
func (r *run) rebuild(list []ops.Op) error {
	_ = r.prop.Reject()
	prop, err := r.p.Manager.New()
	if err != nil {
		return err
	}
	r.prop = prop
	for _, op := range list {
		if err := prop.Add(op); err != nil {
			return err
		}
	}
	return nil
}

func violationByID(rep drc.Report, id string) *drc.Violation {
	for i := range rep.Violations {
		if rep.Violations[i].ID == id {
			return &rep.Violations[i]
		}
	}
	return nil
}

var compass = [8][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {0.7071, 0.7071}, {-0.7071, 0.7071}, {0.7071, -0.7071}, {-0.7071, -0.7071}}

// candidates are absolute move_component ops for every unlocked footprint whose box contains one of the
// violation's item positions. Components are found by position, never by reference designator.
func (r *run) candidates(v drc.Violation) []ops.Op {
	// moving a footprint cannot repair via geometry, and edge errors are left to the copper edits
	if v.Category != drc.CatClearance && v.Category != drc.CatShort {
		return nil
	}
	snap := r.prop.Snapshot()
	var out []ops.Op
	var comps []boardctx.Component
	for _, c := range snap.Components {
		if c.Locked {
			continue
		}
		for _, it := range v.Items {
			if it.X >= c.BBox[0] && it.X <= c.BBox[2] && it.Y >= c.BBox[1] && it.Y <= c.BBox[3] {
				comps = append(comps, c)
				break
			}
		}
	}
	short := 0.3
	var hint *[2]float64
	if g := boardctx.GapOf(v); g != nil {
		short, hint = g.ShortfallMM, g.AwayFrom
	}
	dirs := compass[:]
	if hint != nil {
		dirs = append([][2]float64{*hint, {-hint[0], -hint[1]}}, dirs...)
	}
	for _, f := range []float64{1.1, 1.6, 2.5, 4} { // smallest moves first, across all components and directions
		d := math.Round((short*f+0.05)*1000) / 1000
		for _, c := range comps {
			for _, u := range dirs {
				b, _ := json.Marshal(map[string]float64{"x": math.Round((c.X+u[0]*d)*1000) / 1000, "y": math.Round((c.Y+u[1]*d)*1000) / 1000})
				out = append(out, ops.Op{Name: "move_component", Target: c.ID, Params: b})
			}
		}
	}
	return out
}

// DefaultMaxCopperReduction is the largest fraction of a track's width or a via's diameter the solver may
// remove. It is a design-judgment limit, not a fabrication rule: real DRC still decides whether the
// narrowed copper is legal (track-width, annular-ring and via-size rules), and the review card shows every
// edit so a person can reject one that is electrically unwise (current capacity, impedance).
const DefaultMaxCopperReduction = 0.25

// narrowedTo returns the smallest reduced width (or via diameter) that closes shortfall on a copper object
// of size cur: the gap grows by half the size reduction, so the reduction is twice the shortfall plus a
// small margin. It reports false when that exceeds the allowed fraction of cur.
func narrowedTo(cur, shortfall, maxReduction float64) (float64, bool) {
	if cur <= 0 || shortfall <= 0 || maxReduction <= 0 {
		return 0, false
	}
	to := math.Round((cur-2*(shortfall+0.01))*1000) / 1000
	if to <= 0 || to < cur*(1-maxReduction) {
		return 0, false
	}
	return to, true
}

// narrowCandidates are edit_object ops that shrink a track or via named by the violation just enough to
// close its clearance shortfall, smallest relative reduction first. Objects are addressed by the UUID the
// violation carries. Footprint moves are tried after these: narrowing cannot disconnect anything.
func (r *run) narrowCandidates(v drc.Violation, snap *boardctx.Snapshot) []ops.Op {
	maxRed := r.p.MaxCopperReduction
	if maxRed == 0 {
		maxRed = DefaultMaxCopperReduction
	}
	g := boardctx.GapOf(v)
	if g == nil || maxRed < 0 {
		return nil
	}
	type cand struct {
		op  ops.Op
		red float64
	}
	var cs []cand
	for _, it := range v.Items {
		for _, sg := range snap.Segments {
			if sg.ID != it.UUID {
				continue
			}
			if to, ok := narrowedTo(sg.Width, g.ShortfallMM, maxRed); ok {
				b, _ := json.Marshal(map[string]float64{"width": to})
				cs = append(cs, cand{ops.Op{Name: "edit_object", Target: sg.ID, Params: b}, (sg.Width - to) / sg.Width})
			}
		}
		for _, via := range snap.Vias {
			if via.ID != it.UUID {
				continue
			}
			if to, ok := narrowedTo(via.Size, g.ShortfallMM, maxRed); ok {
				b, _ := json.Marshal(map[string]float64{"size": to})
				cs = append(cs, cand{ops.Op{Name: "edit_object", Target: via.ID, Params: b}, (via.Size - to) / via.Size})
			}
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].red < cs[j].red })
	out := make([]ops.Op, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.op)
	}
	return out
}

// enlargeCandidates are edit_object ops that grow (or, for the annular ring, shrink the drill of) a via named
// by the violation until it meets its minimum, addressed by the UUID the violation carries. Enlarging can
// crowd a neighbour, which only real DRC can tell, so every candidate is gated like any other.
func (r *run) enlargeCandidates(v drc.Violation, snap *boardctx.Snapshot) []ops.Op {
	rule := boardctx.SizeRuleOf(v)
	if rule == nil {
		return nil
	}
	round3 := func(f float64) float64 { return math.Round(f*1000) / 1000 }
	var out []ops.Op
	for _, it := range v.Items {
		for _, via := range snap.Vias {
			if via.ID != it.UUID {
				continue
			}
			size := rule.MinMM
			if rule.Kind == "annular" {
				// ring = (size-drill)/2, so the size grows by twice the ring's shortfall
				size = via.Size + 2*(rule.ShortfallMM+0.005)
			}
			if size = round3(size); size > via.Size {
				b, _ := json.Marshal(map[string]float64{"size": size})
				out = append(out, ops.Op{Name: "edit_object", Target: via.ID, Params: b})
			}
			if rule.Kind == "annular" {
				if drill := round3(via.Drill - 2*(rule.ShortfallMM+0.005)); drill > 0 {
					b, _ := json.Marshal(map[string]float64{"drill": drill})
					out = append(out, ops.Op{Name: "edit_object", Target: via.ID, Params: b})
				}
			}
		}
	}
	return out
}

// copperOnly is the first-pass candidate source: edits to the copper the violation names, on the current fork.
func (r *run) copperOnly(v drc.Violation) []ops.Op {
	snap := r.prop.Snapshot()
	if v.Category == drc.CatAnnular {
		return r.enlargeCandidates(v, snap)
	}
	return r.narrowCandidates(v, snap)
}
