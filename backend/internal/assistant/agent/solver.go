package agent

import (
	"context"
	"encoding/json"
	"errors"
	"math"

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
search:
	for _, id := range targets {
		v := violationByID(r.base, id)
		if v == nil || solved[v.Fingerprint] {
			continue
		}
		for _, cand := range r.candidates(*v) {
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
				break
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
	snap := r.prop.Snapshot()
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
	var out []ops.Op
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
