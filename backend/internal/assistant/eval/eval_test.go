package eval

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/agent"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

func realRunner(t *testing.T) drc.Runner {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	if exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run() != nil {
		t.Skip("no kicad image")
	}
	b := batch.KiCadBuild{Name: "k9", DockerImage: "kicad/kicad:9.0", Supports: map[batch.Operation]bool{batch.OpDRC: true}, MaxOpenableFormatVersion: 20241229}
	return drc.SandboxRunner{Sandbox: batch.NewSandbox([]batch.KiCadBuild{b}, t.TempDir(), 2, 120*time.Second, 2_000_000)}
}

func boardText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/boards/" + name + ".kicad_pcb")
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	return string(b)
}

const fmtV = 20241229

func genCase(t *testing.T, r drc.Runner) Case {
	t.Helper()
	c, err := Generate(context.Background(), r, "small", boardText(t, "small"), fmtV, NudgeFootprint, 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestGenerateIsReproducibleAndLabelledByRealDRC(t *testing.T) {
	r := realRunner(t)
	a := genCase(t, r)
	b, err := Generate(context.Background(), r, "small", boardText(t, "small"), fmtV, NudgeFootprint, a.Seed, 1)
	if err != nil {
		t.Fatal(err)
	}
	if a.BoardSHA != b.BoardSHA || a.Seed != b.Seed {
		t.Fatal("same board, kind and seed must yield the same perturbed board")
	}
	if len(a.Targets) == 0 || len(a.Truth) != 1 || len(a.Perturbation) != 1 {
		t.Fatalf("case incomplete: %+v", a)
	}
	for _, id := range a.Targets {
		found := false
		for _, v := range a.Report.Violations {
			if v.ID == id && v.Severity == "error" {
				found = true
			}
		}
		if !found {
			t.Fatalf("target %s is not an error in the case's real report", id)
		}
	}
}

func TestOracleClearsAndIsPresented(t *testing.T) {
	r := realRunner(t)
	c := genCase(t, r)
	res, err := RunCase(context.Background(), c, &ScriptedModel{Ops: c.Truth}, r, budget.Ceilings{})
	if err != nil {
		t.Fatal(err)
	}
	x := res.Result
	if x.Outcome != agent.OutcomeCleared || x.Proposal == nil || x.Cleared != x.Targeted || x.IntroducedErrors != 0 {
		t.Fatalf("oracle should clear all targets with no regressions: %+v", x)
	}
	if x.DRCRuns != 1 {
		t.Fatalf("one explicit check should suffice (final state already checked), got %d DRC runs", x.DRCRuns)
	}
	if x.Hallucinated != 0 || len(x.Citations) == 0 {
		t.Fatalf("citations: %+v hallucinated=%d", x.Citations, x.Hallucinated)
	}
	m := Aggregate([]CaseResult{res}, nil)
	if m.SolvedFraction != 1 || m.PresentedWithNewErrors != 0 || m.CostKnown {
		t.Fatalf("metrics %+v (unpriced model must report unknown cost)", m)
	}
}

func TestDoNothingIsNoFixAndNotPresented(t *testing.T) {
	r := realRunner(t)
	c := genCase(t, r)
	res, _ := RunCase(context.Background(), c, &assistant.FakeModel{Script: []assistant.Response{
		{Message: assistant.Message{Role: assistant.RoleAssistant, Content: "I could not find a safe fix."}},
	}}, r, budget.Ceilings{})
	if res.Result.Outcome != agent.OutcomeNoFix || res.Result.Proposal != nil {
		t.Fatalf("%+v", res.Result)
	}
}

// The regression gate: a fix that also breaks something else is never presented.
func TestRegressionIsNeverPresented(t *testing.T) {
	r := realRunner(t)
	c := genCase(t, r)
	live, _ := load(c.Board)
	var extra []ops.Op
	for s := int64(100); s < 130 && extra == nil; s++ {
		pert, _, err := perturbation(boardctx.Take(live), NudgeFootprint, s)
		if err == nil && pert[0].Target != c.Truth[0].Target {
			extra = pert
		}
	}
	if extra == nil {
		t.Skip("no second footprint to break")
	}
	res, _ := RunCase(context.Background(), c, &ScriptedModel{Ops: append(append([]ops.Op{}, c.Truth...), extra...)}, r, budget.Ceilings{})
	x := res.Result
	if x.Proposal != nil {
		t.Fatalf("a proposal that introduces errors must not be presented: %+v", x)
	}
	if x.Outcome != agent.OutcomeRegressed && x.Outcome != agent.OutcomeCleared {
		t.Fatalf("unexpected outcome %s", x.Outcome)
	}
	if x.Outcome == agent.OutcomeCleared {
		t.Skip("the extra nudge happened not to introduce an error on this board; gate not exercised")
	}
}

func TestOracleFitsInOneDRCRun(t *testing.T) {
	r := realRunner(t)
	c := genCase(t, r)
	m := &ScriptedModel{Ops: c.Truth}
	res, _ := RunCase(context.Background(), c, m, r, budget.Ceilings{MaxDRCRuns: 1})
	if res.Result.Proposal == nil || res.Result.Outcome != agent.OutcomeCleared {
		t.Fatalf("one allowed DRC run is enough for the oracle: %+v", res.Result)
	}
}

func TestReportShape(t *testing.T) {
	rep := NewReport("scripted/oracle", nil, []CaseResult{{Case: "b"}, {Case: "a"}}, budget.DefaultCeilings(), nil)
	if rep.Provider != "scripted" || rep.Results[0].Case != "a" || rep.Date == "" {
		t.Fatalf("%+v", rep)
	}
}

// A real board's own baseline errors (no synthetic perturbation): the solver's copper narrowing must clear a
// meaningful share of the clearance errors on suzyqboard with real DRC and introduce no error.
func TestSolverClearsRealClearanceErrorsByNarrowingCopper(t *testing.T) {
	r := realRunner(t)
	txt := boardText(t, "suzyqboard")
	base, err := r.Run(context.Background(), txt, fmtV)
	if err != nil {
		t.Fatal(err)
	}
	c := Case{Name: "suzyqboard-real", Board: txt, FormatVersion: fmtV, Report: base}
	for _, v := range base.Violations {
		if v.Severity == "error" && v.Category == drc.CatClearance {
			c.Targets = append(c.Targets, v.ID)
		}
	}
	ceil := budget.DefaultCeilings()
	ceil.MaxIterations, ceil.MaxDRCRuns, ceil.WallClock = 500, 80, 20*time.Minute
	res, err := RunCaseSolver(context.Background(), c, r, ceil)
	if err != nil {
		t.Fatal(err)
	}
	x := res.Result
	if x.IntroducedErrors != 0 {
		t.Fatalf("a presented solver result must introduce no error: %+v", x)
	}
	if x.Proposal == nil || x.Cleared < 10 {
		t.Fatalf("expected at least 10 of %d clearance errors cleared, got outcome=%s cleared=%d stop=%q", x.Targeted, x.Outcome, x.Cleared, x.StopReason)
	}
	t.Logf("outcome=%s cleared=%d/%d ops=%d drc=%d", x.Outcome, x.Cleared, x.Targeted, len(x.Ops), x.DRCRuns)
}

// Undersized vias on a real board's own baseline: enlarging them must clear a meaningful share under real DRC
// with no new error (an enlargement that crowds a neighbour is rejected by the gate).
func TestSolverClearsRealViaSizeErrorsByEnlargingVias(t *testing.T) {
	r := realRunner(t)
	txt := boardText(t, "megadesk")
	base, err := r.Run(context.Background(), txt, fmtV)
	if err != nil {
		t.Fatal(err)
	}
	c := Case{Name: "megadesk-real", Board: txt, FormatVersion: fmtV, Report: base}
	for _, v := range base.Violations {
		if v.Severity == "error" && v.Category == drc.CatAnnular {
			c.Targets = append(c.Targets, v.ID)
		}
	}
	if len(c.Targets) == 0 {
		t.Skip("board has no via-size errors")
	}
	ceil := budget.DefaultCeilings()
	ceil.MaxIterations, ceil.MaxDRCRuns, ceil.WallClock = 500, 150, 30*time.Minute
	res, err := RunCaseSolver(context.Background(), c, r, ceil)
	if err != nil {
		t.Fatal(err)
	}
	x := res.Result
	if x.IntroducedErrors != 0 {
		t.Fatalf("a presented solver result must introduce no error: %+v", x)
	}
	if x.Proposal == nil || x.Cleared < 20 {
		t.Fatalf("expected at least 20 of %d via-size errors cleared, got outcome=%s cleared=%d stop=%q", x.Targeted, x.Outcome, x.Cleared, x.StopReason)
	}
	t.Logf("outcome=%s cleared=%d/%d ops=%d drc=%d", x.Outcome, x.Cleared, x.Targeted, len(x.Ops), x.DRCRuns)
}

// Board-edge errors on real boards' own baselines: narrowing the offending track or via clears some. Many edge
// errors are unfixable this way (pad offenders, or a shortfall beyond the narrowing cap), so the assertion is
// on the total across boards.
func TestSolverClearsRealEdgeErrorsByNarrowingCopper(t *testing.T) {
	r := realRunner(t)
	total := 0
	for _, name := range []string{"minuet_light", "pmw3610", "mumo", "ds4typec"} {
		txt := boardText(t, name)
		base, err := r.Run(context.Background(), txt, fmtV)
		if err != nil {
			t.Fatal(err)
		}
		c := Case{Name: name + "-edge", Board: txt, FormatVersion: fmtV, Report: base}
		for _, v := range base.Violations {
			if v.Severity == "error" && v.Category == drc.CatEdge {
				c.Targets = append(c.Targets, v.ID)
			}
		}
		if len(c.Targets) == 0 {
			continue
		}
		ceil := budget.DefaultCeilings()
		ceil.MaxIterations, ceil.MaxDRCRuns, ceil.WallClock = 500, 40, 10*time.Minute
		res, err := RunCaseSolver(context.Background(), c, r, ceil)
		if err != nil {
			t.Fatal(err)
		}
		x := res.Result
		if x.IntroducedErrors != 0 {
			t.Fatalf("%s: a presented solver result must introduce no error: %+v", name, x)
		}
		t.Logf("%s: outcome=%s cleared=%d/%d ops=%d drc=%d", name, x.Outcome, x.Cleared, x.Targeted, len(x.Ops), x.DRCRuns)
		total += x.Cleared
	}
	if total < 1 {
		t.Fatal("expected at least one edge error cleared across the boards")
	}
}
