// Package eval is Phase 6 Track X: the harness that answers "does the AI work" with measurements, not demos
// (AI non-negotiable 8). It builds seeded synthetic cases from a real board by perturbing it and labelling the
// result with REAL kicad-cli DRC (never a mock), runs the proposer on each, and aggregates the metrics the
// merge gate needs. Everything is deterministic given (board, kind, seed) except the model and kicad-cli.
package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/agent"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/proposal"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

// Kind of seeded perturbation.
type Kind string

// Perturbation kinds.
const (
	// NudgeFootprint moves one unlocked footprint toward its nearest neighbour until their bodies overlap.
	NudgeFootprint Kind = "nudge_footprint"
)

// Case is one eval case: a perturbed board, the real DRC report of it, and which of its violations the
// perturbation introduced (the targets), plus the human-known fix that undoes it.
type Case struct {
	Name          string     `json:"name"`
	Kind          Kind       `json:"kind"`
	Seed          int64      `json:"seed"`
	BoardSHA      string     `json:"board_sha256"` // of the perturbed board text
	Board         string     `json:"-"`
	FormatVersion int        `json:"format_version"`
	Perturbation  []ops.Op   `json:"perturbation"`
	Truth         []ops.Op   `json:"truth_fix"`
	Report        drc.Report `json:"-"`
	Targets       []string   `json:"targets"` // violation ids in Report introduced by the perturbation
}

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func load(text string) (*session.Session, error) {
	doc, err := kicad.ParseAsPCB(context.Background(), text)
	if err != nil {
		return nil, err
	}
	return session.New("eval", "eval", doc), nil
}

// Generate builds a case from boardText. It tries seeds seed, seed+1, ... (up to tries) until the
// perturbation, labelled by real DRC, introduces at least one new error. The base report is real DRC of the
// unperturbed board.
func Generate(ctx context.Context, runner drc.Runner, name, boardText string, formatVersion int, kind Kind, seed int64, tries int) (Case, error) {
	baseRep, err := runner.Run(ctx, boardText, formatVersion)
	if err != nil {
		return Case{}, fmt.Errorf("eval: base DRC: %w", err)
	}
	live, err := load(boardText)
	if err != nil {
		return Case{}, err
	}
	for i := 0; i < tries; i++ {
		s := seed + int64(i)
		pert, truth, err := perturbation(boardctx.Take(live), kind, s)
		if err != nil {
			continue
		}
		mgr := proposal.NewManager(live, ops.Default(), 1)
		p, err := mgr.New()
		if err != nil {
			return Case{}, err
		}
		okAll := true
		for _, op := range pert {
			if err := p.Add(op); err != nil {
				okAll = false
				break
			}
		}
		text := p.Serialize()
		_ = p.Reject()
		if !okAll {
			continue
		}
		rep, err := runner.Run(ctx, text, formatVersion)
		if err != nil {
			return Case{}, fmt.Errorf("eval: perturbed DRC: %w", err)
		}
		d := drc.Compare(baseRep, rep)
		introduced := map[string]bool{}
		for _, v := range d.Introduced {
			if v.Severity == "error" {
				introduced[v.Fingerprint] = true
			}
		}
		if len(introduced) == 0 {
			continue
		}
		c := Case{Name: name, Kind: kind, Seed: s, Board: text, BoardSHA: sha(text), FormatVersion: formatVersion, Perturbation: pert, Truth: truth, Report: rep}
		fixable := false
		for _, v := range rep.Violations {
			if v.Severity == "error" && introduced[v.Fingerprint] {
				c.Targets = append(c.Targets, v.ID)
				if v.Category == drc.CatClearance || v.Category == drc.CatShort {
					fixable = true
				}
			}
		}
		if !fixable {
			continue // nothing the proposer is allowed to attempt; not a valid case
		}
		return c, nil
	}
	return Case{}, fmt.Errorf("eval: no seed in [%d,%d) produced a new DRC error for %s on %s", seed, seed+int64(tries), kind, name)
}

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// perturbation picks ops (and their exact inverse) deterministically from the snapshot and seed.
func perturbation(snap *boardctx.Snapshot, kind Kind, seed int64) (pert, truth []ops.Op, err error) {
	if kind != NudgeFootprint {
		return nil, nil, fmt.Errorf("eval: unknown kind %q", kind)
	}
	rng := rand.New(rand.NewSource(seed))
	var cands []boardctx.Component
	for _, c := range snap.Components {
		if !c.Locked && c.BBox[2] > c.BBox[0] && c.BBox[3] > c.BBox[1] {
			cands = append(cands, c)
		}
	}
	if len(cands) < 2 {
		return nil, nil, fmt.Errorf("eval: not enough footprints to perturb")
	}
	a := cands[rng.Intn(len(cands))]
	acx, acy := (a.BBox[0]+a.BBox[2])/2, (a.BBox[1]+a.BBox[3])/2
	best, bestD := -1, math.Inf(1)
	for i, b := range cands {
		if b.ID == a.ID {
			continue
		}
		bcx, bcy := (b.BBox[0]+b.BBox[2])/2, (b.BBox[1]+b.BBox[3])/2
		if d := math.Hypot(acx-bcx, acy-bcy); d < bestD {
			best, bestD = i, d
		}
	}
	b := cands[best]
	bcx, bcy := (b.BBox[0]+b.BBox[2])/2, (b.BBox[1]+b.BBox[3])/2
	dx, dy := bcx-acx, bcy-acy
	n := math.Hypot(dx, dy)
	if n == 0 {
		return nil, nil, fmt.Errorf("eval: coincident footprints")
	}
	// Slide a toward b until the boxes overlap by ~0.3 mm along the dominant axis.
	halfA := ((a.BBox[2] - a.BBox[0]) + (a.BBox[3] - a.BBox[1])) / 4
	halfB := ((b.BBox[2] - b.BBox[0]) + (b.BBox[3] - b.BBox[1])) / 4
	travel := n - (halfA + halfB) + 0.3
	if travel <= 0 {
		travel = 0.3
	}
	nx, ny := round3(a.X+dx/n*travel), round3(a.Y+dy/n*travel)
	pert = []ops.Op{{Name: "move_component", Target: a.ID, Params: raw(map[string]float64{"x": nx, "y": ny})}}
	truth = []ops.Op{{Name: "move_component", Target: a.ID, Params: raw(map[string]float64{"x": a.X, "y": a.Y})}}
	return pert, truth, nil
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

// CaseResult is one case's outcome.
type CaseResult struct {
	Case    string               `json:"case"`
	Seed    int64                `json:"seed"`
	Result  agent.ProposalResult `json:"result"`
	Verdict string               `json:"verdict"`
	Trace   []string             `json:"trace,omitempty"` // tool calls in order
}

// RunCase runs the proposer on c against a fresh live session of the perturbed board. The model is whatever
// the caller supplies (real, or scripted for harness plumbing tests); DRC is always the runner given.
func RunCase(ctx context.Context, c Case, model assistant.Model, runner drc.Runner, ceil budget.Ceilings) (CaseResult, error) {
	return runCase(ctx, c, model, runner, ceil, false)
}

// RunCaseSolver runs the deterministic solver (no model) on c under the same gate and DRC as RunCase.
func RunCaseSolver(ctx context.Context, c Case, runner drc.Runner, ceil budget.Ceilings) (CaseResult, error) {
	return runCase(ctx, c, nil, runner, ceil, true)
}

func runCase(ctx context.Context, c Case, model assistant.Model, runner drc.Runner, ceil budget.Ceilings, solver bool) (CaseResult, error) {
	live, err := load(c.Board)
	if err != nil {
		return CaseResult{}, err
	}
	reg := ops.Default()
	pr := &agent.Proposer{Model: model, Ceilings: ceil, Registry: reg, Manager: proposal.NewManager(live, reg, 1),
		DRC: runner, FormatVersion: c.FormatVersion, RetryBackoff: time.Millisecond}
	var trace []string
	pr.OnEvent = func(kind, detail string) { trace = append(trace, kind+":"+detail) }
	var res agent.ProposalResult
	if solver {
		res = pr.Solve(ctx, c.Report, live.CurrentDocVersion(), c.Targets)
	} else {
		res = pr.Propose(ctx, c.Report, live.CurrentDocVersion(), c.Targets)
	}
	return CaseResult{Case: c.Name, Seed: c.Seed, Result: res, Verdict: string(res.Outcome), Trace: trace}, nil
}

// Metrics aggregates case results into the merge-gate numbers. Presented counts proposals a human would see.
type Metrics struct {
	Cases                  int      `json:"cases"`
	Cleared                int      `json:"cleared"`
	Partial                int      `json:"partial"`
	NoFix                  int      `json:"no_fix_found"`
	Regressed              int      `json:"regressed"`
	StoppedCeiling         int      `json:"stopped_ceiling"`
	Failed                 int      `json:"failed"`
	Presented              int      `json:"presented"`
	PresentedWithNewErrors int      `json:"presented_with_new_errors"` // must be 0: the introduced-violation rate among presented
	TargetsTotal           int      `json:"targets_total"`
	TargetsCleared         int      `json:"targets_cleared"`
	SolvedFraction         float64  `json:"solved_fraction"` // targets cleared / targets total
	HallucinatedIDs        int      `json:"hallucinated_ids"`
	TokensIn               int      `json:"tokens_in"`
	TokensOut              int      `json:"tokens_out"`
	DRCRuns                int      `json:"drc_runs"`
	WallSeconds            float64  `json:"wall_seconds"`
	CostUSD                float64  `json:"cost_usd"`
	CostKnown              bool     `json:"cost_known"`
	CostPerSolved          *float64 `json:"cost_per_solved_violation_usd,omitempty"`
}

// Aggregate computes Metrics. Prices may be nil (cost then unknown, not zero).
func Aggregate(rs []CaseResult, prices budget.Prices) Metrics {
	m := Metrics{Cases: len(rs), CostKnown: true}
	for _, r := range rs {
		x := r.Result
		switch x.Outcome {
		case agent.OutcomeCleared:
			m.Cleared++
		case agent.OutcomePartial:
			m.Partial++
		case agent.OutcomeNoFix:
			m.NoFix++
		case agent.OutcomeRegressed:
			m.Regressed++
		case agent.OutcomeCeiling:
			m.StoppedCeiling++
		default:
			m.Failed++
		}
		if x.Proposal != nil {
			m.Presented++
			if x.IntroducedErrors > 0 {
				m.PresentedWithNewErrors++
			}
		}
		m.TargetsTotal += x.Targeted
		if x.Proposal != nil {
			m.TargetsCleared += x.Cleared
		}
		m.HallucinatedIDs += x.Hallucinated
		m.TokensIn += x.Usage.TokensIn
		m.TokensOut += x.Usage.TokensOut
		m.DRCRuns += x.DRCRuns
		m.WallSeconds += x.Wall.Seconds()
		if c, ok := prices.Cost(x.Model, x.Usage); ok {
			m.CostUSD += c
		} else {
			m.CostKnown = false
		}
	}
	if m.TargetsTotal > 0 {
		m.SolvedFraction = float64(m.TargetsCleared) / float64(m.TargetsTotal)
	}
	if m.CostKnown && m.TargetsCleared > 0 {
		c := m.CostUSD / float64(m.TargetsCleared)
		m.CostPerSolved = &c
	}
	return m
}

// Report is the dated, reproducible record of one eval run.
type Report struct {
	Date     string       `json:"date"`
	Model    string       `json:"model"`
	Provider string       `json:"provider"`
	Ceilings string       `json:"ceilings"`
	Cases    []Case       `json:"cases"`
	Results  []CaseResult `json:"results"`
	Metrics  Metrics      `json:"metrics"`
}

// NewReport assembles a Report. Case boards are identified by SHA-256, not embedded.
func NewReport(model string, cs []Case, rs []CaseResult, ceil budget.Ceilings, prices budget.Prices) Report {
	prov := model
	for i := range model {
		if model[i] == '/' {
			prov = model[:i]
			break
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Case < rs[j].Case })
	return Report{Date: time.Now().UTC().Format("2006-01-02"), Model: model, Provider: prov, Ceilings: ceil.String(),
		Cases: cs, Results: rs, Metrics: Aggregate(rs, prices)}
}
