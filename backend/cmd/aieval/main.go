// Command aieval is `make ai-eval`: it runs the Track X eval against the REAL configured model and REAL
// kicad-cli DRC (Docker, kicad/kicad:9.0) and writes a dated JSON report. It costs money and takes minutes, so
// it is never part of `make verify`. Results are the only sanctioned source for AI quality claims.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/agent"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/eval"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/provider"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

func main() {
	boards := flag.String("boards", "small,medium", "comma-separated corpus board names (without extension)")
	corpus := flag.String("corpus", "testdata/boards", "corpus directory")
	seeds := flag.Int("seeds", 3, "cases per board (seeds 1..N, each retried until real DRC shows a new error)")
	out := flag.String("out", "", "report path (default tmp/ai_eval_<date>_<model>.json)")
	iters := flag.Int("iters", 0, "override the per-proposal model round-trip ceiling (0 = default)")
	verbose := flag.Bool("verbose", false, "log every model tool call (with arguments) and tool result to stderr")
	useSolver := flag.Bool("solver", false, "run the deterministic nudge solver instead of the model (no API calls)")
	drcRuns := flag.Int("drc", 0, "override the per-proposal real-DRC run ceiling (0 = default)")
	baseline := flag.Bool("baseline", false, "with -solver: target each board's own auto-fixable DRC errors instead of a perturbation; -boards all runs the whole corpus")
	flag.Parse()

	var model assistant.Model
	if !*useSolver {
		var err error
		if model, err = provider.ModelFromEnv(); err != nil {
			log.Fatalf("aieval: %v", err)
		}
	}
	if *verbose && model != nil {
		model = tracingModel{model}
	}
	prices, err := provider.PricesFromEnv()
	if err != nil {
		log.Fatalf("aieval: %v", err)
	}
	b := batch.KiCadBuild{Name: "kicad-9.0-docker", DockerImage: "kicad/kicad:9.0", Supports: map[batch.Operation]bool{batch.OpDRC: true}, MaxOpenableFormatVersion: 20241229}
	runner := drc.SandboxRunner{Sandbox: batch.NewSandbox([]batch.KiCadBuild{b}, os.TempDir(), 2, 5*time.Minute, 2_000_000)}
	ceil := budget.DefaultCeilings()
	if *useSolver {
		ceil.MaxIterations, ceil.MaxDRCRuns, ceil.WallClock = 500, 40, 20*time.Minute
	}
	if *drcRuns > 0 {
		ceil.MaxDRCRuns = *drcRuns
	}
	if *iters > 0 {
		ceil.MaxIterations = *iters
	}
	ctx := context.Background()

	var cases []eval.Case
	var results []eval.CaseResult
	names := strings.Split(*boards, ",")
	if *boards == "all" {
		names = corpusBoards(*corpus)
	}
	for _, name := range names {
		if *baseline {
			if !*useSolver {
				log.Fatal("aieval: -baseline requires -solver")
			}
			c, res, ok := runBaseline(ctx, runner, ceil, *corpus, name)
			if ok {
				cases = append(cases, c)
				results = append(results, res)
			}
			continue
		}
		raw, err := os.ReadFile(filepath.Join(*corpus, name+".kicad_pcb"))
		if err != nil {
			log.Fatalf("aieval: %v", err)
		}
		for s := int64(1); s <= int64(*seeds); s++ {
			c, err := eval.Generate(ctx, runner, name, string(raw), 20241229, eval.NudgeFootprint, s*100, 12)
			if err != nil {
				log.Printf("aieval: skipping %s seed %d: %v", name, s, err)
				continue
			}
			var res eval.CaseResult
			if *useSolver {
				res, err = eval.RunCaseSolver(ctx, c, runner, ceil)
			} else {
				res, err = eval.RunCase(ctx, c, model, runner, ceil)
			}
			if err != nil {
				log.Fatalf("aieval: %v", err)
			}
			cases = append(cases, c)
			results = append(results, res)
			log.Printf("%s seed %d: %s (cleared %d/%d)", name, c.Seed, res.Verdict, res.Result.Cleared, res.Result.Targeted)
		}
	}
	modelID := agent.SolverModelID
	if model != nil {
		modelID = model.ID()
	}
	rep := eval.NewReport(modelID, cases, results, ceil, prices)
	path := *out
	if path == "" {
		path = filepath.Join("..", "tmp", fmt.Sprintf("ai_eval_%s_%s.json", rep.Date, strings.ReplaceAll(modelID, "/", "_")))
	}
	data, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatal(err)
	}
	m := rep.Metrics
	fmt.Printf("model=%s cases=%d solved=%.2f presented=%d presented_with_new_errors=%d hallucinated=%d cost_usd=%.4f (known=%v)\nreport: %s\n",
		rep.Model, m.Cases, m.SolvedFraction, m.Presented, m.PresentedWithNewErrors, m.HallucinatedIDs, m.CostUSD, m.CostKnown, path)
}

// corpusBoards lists the corpus board names (file names without extension), sorted.
func corpusBoards(dir string) []string {
	files, err := filepath.Glob(filepath.Join(dir, "*.kicad_pcb"))
	if err != nil {
		log.Fatalf("aieval: %v", err)
	}
	var names []string
	for _, f := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(f), ".kicad_pcb"))
	}
	sort.Strings(names)
	return names
}

// runBaseline runs the solver on a board's own error violations that triage marks auto-fixable. ok is false
// when the board could not be run or has nothing fixable; failures are logged, not fatal, so one unreadable
// corpus file does not end a whole-corpus run.
func runBaseline(ctx context.Context, runner drc.Runner, ceil budget.Ceilings, corpus, name string) (eval.Case, eval.CaseResult, bool) {
	raw, err := os.ReadFile(filepath.Join(corpus, name+".kicad_pcb"))
	if err != nil {
		log.Printf("aieval: %s: %v", name, err)
		return eval.Case{}, eval.CaseResult{}, false
	}
	text := string(raw)
	base, err := runner.Run(ctx, text, 20241229)
	if err != nil {
		log.Printf("%s: SKIP baseline DRC failed: %v", name, err)
		return eval.Case{}, eval.CaseResult{}, false
	}
	c := eval.Case{Name: name, Kind: "baseline", Board: text, FormatVersion: 20241229, Report: base}
	groups, _ := agent.Triage(base)
	for _, g := range groups {
		if g.Fixability == agent.FixAuto {
			c.Targets = append(c.Targets, g.Violations...)
		}
	}
	if len(c.Targets) == 0 {
		log.Printf("%s: SKIP no auto-fixable errors (%d errors total)", name, base.ErrorCount())
		return eval.Case{}, eval.CaseResult{}, false
	}
	res, err := eval.RunCaseSolver(ctx, c, runner, ceil)
	if err != nil {
		log.Printf("%s: SKIP %v", name, err)
		return eval.Case{}, eval.CaseResult{}, false
	}
	log.Printf("%s: %s cleared %d/%d introduced=%d errors_before=%d errors_after=%d drc=%d stop=%q", name, res.Verdict,
		res.Result.Cleared, res.Result.Targeted, res.Result.IntroducedErrors, res.Result.ErrorsBefore, res.Result.ErrorsAfter, res.Result.DRCRuns, res.Result.StopReason)
	return c, res, true
}

// tracingModel logs each tool call the model makes and the last tool result it was shown.
type tracingModel struct{ assistant.Model }

func (t tracingModel) Generate(ctx context.Context, req assistant.Request) (assistant.Response, error) {
	if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == assistant.RoleTool {
		m := req.Messages[n-1]
		c := m.Content
		if len(c) > 400 {
			c = c[:400] + "..."
		}
		log.Printf("  result %s: %s", m.ToolName, c)
	}
	resp, err := t.Model.Generate(ctx, req)
	for _, tc := range resp.Message.ToolCalls {
		log.Printf("  call %s %s", tc.Name, tc.Args)
	}
	if len(resp.Message.ToolCalls) == 0 && resp.Message.Content != "" {
		log.Printf("  says: %s", resp.Message.Content)
	}
	return resp, err
}
