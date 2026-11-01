package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/proposal"
)

// ProposalOutcome ends a Track D run.
type ProposalOutcome string

// Proposal outcomes. Only Cleared and Partial yield a proposal for human review.
const (
	OutcomeCleared      ProposalOutcome = "cleared"      // every targeted violation cleared, no new errors
	OutcomePartial      ProposalOutcome = "partial"      // some cleared, no new errors
	OutcomeNoFix        ProposalOutcome = "no_fix_found" // nothing cleared (or no ops)
	OutcomeRegressed    ProposalOutcome = "regressed"    // introduced new errors: never presented
	OutcomeCeiling      ProposalOutcome = "stopped_ceiling"
	OutcomeProposerFail ProposalOutcome = "model_error"
	OutcomeUnsafe       ProposalOutcome = "unsafe_skipped" // nothing in scope is auto-fixable
)

// ProposalResult is a Track D run's structured outcome.
type ProposalResult struct {
	Outcome            ProposalOutcome    `json:"outcome"`
	StopReason         string             `json:"stop_reason,omitempty"`
	Proposal           *proposal.Proposal `json:"-"` // non-nil only when presentable (cleared/partial)
	ProposalID         string             `json:"proposal_id,omitempty"`
	Ops                []ops.Op           `json:"ops,omitempty"`
	Diff               proposal.Diff      `json:"diff"`
	Targeted           int                `json:"targeted"`
	Cleared            int                `json:"cleared"`
	IntroducedErrors   int                `json:"introduced_errors"`
	IntroducedWarnings int                `json:"introduced_warnings"`
	ErrorsBefore       int                `json:"errors_before"`
	ErrorsAfter        int                `json:"errors_after"`
	Delta              DeltaView          `json:"delta"`
	Summary            string             `json:"summary"`
	Citations          []Citation         `json:"citations"`
	Hallucinated       int                `json:"hallucinated_ids"`
	NotAttempted       []NotAttempted     `json:"not_attempted"`
	Usage              assistant.Usage    `json:"usage"`
	ToolCalls          int                `json:"tool_calls"`
	Iterations         int                `json:"iterations"`
	DRCRuns            int                `json:"drc_runs"`
	Wall               time.Duration      `json:"wall"`
	Model              string             `json:"model"`
	BaseDocVersion     uint64             `json:"base_doc_version"`
}

// ViolationBrief is a violation in a delta table.
type ViolationBrief struct {
	ID       string   `json:"id"` // id in the report it came from (cleared: the base report; introduced: the checked fork's report)
	Type     string   `json:"type"`
	Severity string   `json:"severity"`
	Category string   `json:"category"`
	Items    []string `json:"items"`
	Target   bool     `json:"target"`
}

// DeltaView is the review surface's DRC delta table: cleared / introduced / unchanged (count only).
type DeltaView struct {
	Cleared        []ViolationBrief `json:"cleared"`
	Introduced     []ViolationBrief `json:"introduced"`
	UnchangedCount int              `json:"unchanged_count"`
}

func briefs(vs []drc.Violation, target map[string]bool) []ViolationBrief {
	out := make([]ViolationBrief, 0, len(vs))
	for _, v := range vs {
		out = append(out, ViolationBrief{ID: v.ID, Type: v.Type, Severity: v.Severity, Category: v.Category, Items: itemIDs(v), Target: target[v.Fingerprint]})
	}
	return out
}

// ProposerSystemPrompt is the proposer role (separate from the analyst: generation and verification stay in
// separate contexts, agent contract 3.6).
const ProposerSystemPrompt = `You fix design-rule (DRC) violations on a PCB by proposing edits on a private copy of the board. Nothing you do touches the real board; a human reviews and merges the result.

How to work:
- Query with the read tools. The violation list and positions describe the board BEFORE your edits.
- For a clearance violation, violation_detail gives gap.shortfall_mm (how much more clearance is needed). If it also gives a unit vector, moving the first item along it by a little more than the shortfall widens the gap; otherwise work out the direction from the nearby objects. Do not repeat a move that already failed.
- Make edits with the edit tools (move_component, create_trace, delete_object, ...). Address objects only by the ids the tools return, never by reference designator.
- Call check_drc to run the real design-rule check on your current edits. It reports which target violations are cleared and whether you introduced new errors. Only real DRC decides if a fix worked; do not claim success without it.
- You have a small, hard budget of DRC checks. Make a considered edit, then check.
- You may not edit the board outline, change locked parts, or change net assignments. Prefer the smallest change that clears a violation (e.g. move one part a little) and avoid creating new violations.
- When done (or if you cannot find a safe fix), stop calling tools and reply with a short summary: what you changed and why, citing objects as [id:<id>] and violations as [v:<id>].`

// Proposer runs the Track D loop for one set of target violations.
type Proposer struct {
	Model         assistant.Model
	Ceilings      budget.Ceilings
	Registry      *ops.Registry
	Manager       *proposal.Manager
	DRC           drc.Runner
	FormatVersion int
	RetryBackoff  time.Duration
	OnEvent       func(kind, detail string)
	// MaxCopperReduction caps how much the deterministic solver may narrow a track or via, as a fraction
	// of its current size. Zero means DefaultMaxCopperReduction; negative disables narrowing.
	MaxCopperReduction float64
}

// Tools returns the read tools, one tool per allowed op, and check_drc.
func (p *Proposer) Tools() []assistant.ToolSpec {
	tools := boardctx.Tools()
	for _, name := range p.Registry.Names() {
		sch, _ := p.Registry.Schema(name)
		spec, _ := p.Registry.Spec(name)
		tools = append(tools, assistant.ToolSpec{Name: name, Description: spec.Description, Schema: sch})
	}
	return append(tools, assistant.ToolSpec{Name: "check_drc", Description: "Run real DRC on your edits so far; reports target violations cleared and any new errors introduced.",
		Schema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}})
}

// run is one Propose call's mutable state.
type run struct {
	p        *Proposer
	meter    *budget.Meter
	prop     *proposal.Proposal
	base     drc.Report
	targetFP map[string]bool
	res      ProposalResult

	checked     *drc.Report // real report of the fork as serialized at checkedText
	checkedText string
}

// Propose tries to clear targets (violation ids from base) on a fork of the board. base is the real DRC
// report of the live board at baseDocVersion. The proposal is presented (Result.Proposal non-nil) only when a
// real DRC report of its exact serialized fork shows no new errors and at least one target cleared.
func (p *Proposer) Propose(ctx context.Context, base drc.Report, baseDocVersion uint64, targets []string) ProposalResult {
	r, accepted, early, cancel := p.start(ctx, base, baseDocVersion, targets)
	defer cancel()
	if early != nil {
		return *early
	}
	return r.loopAndClean(ctx, func(ctx context.Context) ProposalResult { return r.loop(ctx, accepted) })
}

// start does the setup both the model loop and the solver share: meter, triage, target selection and the
// first open proposal. early is non-nil when the run ends before any edit is possible.
func (p *Proposer) start(ctx context.Context, base drc.Report, baseDocVersion uint64, targets []string) (r *run, accepted []string, early *ProposalResult, cancel context.CancelFunc) {
	meter, _, cancel := budget.NewMeter(ctx, p.Ceilings)
	r = &run{p: p, meter: meter, base: base, targetFP: map[string]bool{}}
	modelID := SolverModelID
	if p.Model != nil {
		modelID = p.Model.ID()
	}
	r.res = ProposalResult{Model: modelID, BaseDocVersion: baseDocVersion, ErrorsBefore: base.ErrorCount()}

	groups, skipped := Triage(base)
	r.res.NotAttempted = skipped
	fixable := map[string]bool{}
	for _, g := range groups {
		if g.Fixability == FixAuto {
			for _, id := range g.Violations {
				fixable[id] = true
			}
		}
	}
	byID := map[string]drc.Violation{}
	for _, v := range base.Violations {
		byID[v.ID] = v
	}
	for _, id := range targets {
		v, ok := byID[id]
		if !ok || !fixable[id] {
			r.res.NotAttempted = append(r.res.NotAttempted, NotAttempted{Category: v.Category, Count: 1, Reason: fmt.Sprintf("violation %q is not an auto-fixable error in this report", id)})
			continue
		}
		r.targetFP[v.Fingerprint] = true
		accepted = append(accepted, id)
	}
	r.res.Targeted = len(r.targetFP)
	if len(accepted) == 0 {
		res := r.finish(OutcomeUnsafe, "no targeted violation is auto-fixable")
		return r, nil, &res, cancel
	}

	prop, err := p.Manager.New()
	if err != nil {
		res := r.finish(OutcomeProposerFail, err.Error())
		return r, nil, &res, cancel
	}
	r.prop = prop
	return r, accepted, nil, cancel
}

// loopAndClean runs body, then rejects the proposal unless it was presented.
func (r *run) loopAndClean(ctx context.Context, body func(context.Context) ProposalResult) ProposalResult {
	defer func() {
		if r.prop != nil && r.res.Proposal == nil && r.prop.Status() == proposal.StatusOpen {
			_ = r.prop.Reject()
		}
	}()
	res := body(ctx)
	r.res = res
	return res
}

func (r *run) finish(o ProposalOutcome, reason string) ProposalResult {
	t := r.meter.Totals()
	r.res.Outcome, r.res.StopReason = o, reason
	r.res.Usage, r.res.ToolCalls, r.res.Iterations, r.res.DRCRuns, r.res.Wall = t.Usage, t.ToolCalls, t.Iterations, t.DRCRuns, t.Wall
	return r.res
}

func (r *run) loop(ctx context.Context, targets []string) ProposalResult {
	an := &Analyst{Model: r.p.Model, RetryBackoff: r.p.RetryBackoff}
	msgs := []assistant.Message{{Role: assistant.RoleUser, Content: r.task(targets)}}
	for {
		if err := r.meter.Iteration(); err != nil {
			return r.conclude(ctx, err)
		}
		resp, err := an.generate(ctx, assistant.Request{System: ProposerSystemPrompt, Messages: msgs, Tools: r.p.Tools()})
		if err != nil {
			if r.meter.Expired() {
				return r.conclude(ctx, &budget.CeilingError{Which: budget.CeilWallClock})
			}
			if ctx.Err() != nil {
				return r.finish(OutcomeProposerFail, "cancelled")
			}
			return r.finish(OutcomeProposerFail, string(assistant.ClassOf(err)))
		}
		r.meter.AddUsage(resp.Usage)
		msgs = append(msgs, resp.Message)
		if len(resp.Message.ToolCalls) == 0 {
			r.res.Summary = resp.Message.Content
			return r.conclude(ctx, nil)
		}
		for _, tc := range resp.Message.ToolCalls {
			if err := r.meter.ToolCall(); err != nil {
				return r.conclude(ctx, err)
			}
			if r.p.OnEvent != nil {
				r.p.OnEvent("tool", tc.Name)
			}
			b, _ := json.Marshal(r.dispatch(ctx, tc))
			msgs = append(msgs, assistant.Message{Role: assistant.RoleTool, ToolCallID: tc.ID, ToolName: tc.Name, Content: string(b)})
		}
	}
}

func (r *run) dispatch(ctx context.Context, tc assistant.ToolCall) any {
	if tc.Name == "check_drc" {
		d, err := r.check(ctx)
		var ce *budget.CeilingError
		switch {
		case errors.As(err, &ce):
			return map[string]string{"error": "DRC check budget exhausted; stop and summarize"}
		case err != nil:
			return map[string]string{"error": "DRC could not run: " + err.Error()}
		}
		return r.describe(d)
	}
	if _, isOp := r.p.Registry.Spec(tc.Name); isOp {
		return r.applyOp(tc)
	}
	raw, err := (&boardctx.Context{Snap: r.prop.Snapshot(), DRC: &r.base}).Call(tc.Name, tc.Args)
	if err != nil {
		return map[string]string{"error": err.Error()}
	}
	return json.RawMessage(raw)
}

// check runs real DRC on the proposal's exact serialized fork and remembers the report.
func (r *run) check(ctx context.Context) (drc.Delta, error) {
	if err := r.meter.DRCRun(); err != nil {
		return drc.Delta{}, err
	}
	text := r.prop.Serialize()
	rep, err := r.p.DRC.Run(ctx, text, r.p.FormatVersion)
	if err != nil {
		return drc.Delta{}, err
	}
	r.checked, r.checkedText = &rep, text
	return drc.Compare(r.base, rep), nil
}

type tally struct{ cleared, remaining, introErr, introWarn int }

func (r *run) tally(d drc.Delta) tally {
	var t tally
	for _, v := range d.Cleared {
		if r.targetFP[v.Fingerprint] {
			t.cleared++
		}
	}
	for _, v := range d.Unchanged {
		if r.targetFP[v.Fingerprint] {
			t.remaining++
		}
	}
	for _, v := range d.Introduced {
		if v.Severity == "error" {
			t.introErr++
		} else {
			t.introWarn++
		}
	}
	return t
}

func (r *run) describe(d drc.Delta) map[string]any {
	t := r.tally(d)
	var sample []map[string]any
	for _, v := range d.Introduced {
		if len(sample) == 10 {
			break
		}
		sample = append(sample, map[string]any{"violation": v.ID, "type": v.Type, "severity": v.Severity, "category": v.Category, "items": itemIDs(v)})
	}
	return map[string]any{"targets_cleared": t.cleared, "targets_remaining": t.remaining,
		"introduced_errors": t.introErr, "introduced_warnings": t.introWarn, "introduced_sample": sample}
}

func (r *run) applyOp(tc assistant.ToolCall) any {
	var args struct {
		Target string          `json:"target"`
		Params json.RawMessage `json:"params"`
	}
	if len(bytes.TrimSpace(tc.Args)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(tc.Args))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}
		}
	}
	if err := r.prop.Add(ops.Op{Name: tc.Name, Target: args.Target, Params: args.Params}); err != nil {
		return map[string]string{"error": err.Error()}
	}
	out := map[string]any{"ok": true}
	if d := r.prop.Diff(); len(d.Created) > 0 {
		out["latest_created_id"] = d.Created[len(d.Created)-1]
	}
	return out
}

// conclude decides the outcome after the model stopped or a ceiling hit. Presentation REQUIRES a real DRC
// report of the exact serialized fork: if the model never checked, or edited after its last check, one final
// check is attempted; with no budget left the proposal is not presented.
func (r *run) conclude(ctx context.Context, stopErr error) ProposalResult {
	var ce *budget.CeilingError
	stopReason := ""
	if errors.As(stopErr, &ce) {
		stopReason = string(ce.Which)
	}
	if len(r.prop.Ops()) == 0 {
		if stopReason != "" {
			return r.finish(OutcomeCeiling, stopReason)
		}
		return r.finish(OutcomeNoFix, "the model made no edits")
	}
	if r.checked == nil || r.checkedText != r.prop.Serialize() {
		if _, err := r.check(ctx); err != nil {
			if errors.As(err, &ce) {
				return r.finish(OutcomeCeiling, "no DRC budget left to verify the final edits ("+string(ce.Which)+")")
			}
			return r.finish(OutcomeProposerFail, "final DRC check unavailable: "+err.Error())
		}
	}
	d := drc.Compare(r.base, *r.checked)
	t := r.tally(d)
	r.res.Cleared, r.res.IntroducedErrors, r.res.IntroducedWarnings = t.cleared, t.introErr, t.introWarn
	r.res.ErrorsAfter = r.checked.ErrorCount()
	r.res.Delta = DeltaView{Cleared: briefs(d.Cleared, r.targetFP), Introduced: briefs(d.Introduced, nil), UnchangedCount: len(d.Unchanged)}
	r.res.Ops, r.res.Diff, r.res.ProposalID = r.prop.Ops(), r.prop.Diff(), r.prop.ID
	r.res.Citations, r.res.Hallucinated = checkCitationsIn(r.res.Summary, r.prop.Snapshot(), &r.base)

	switch {
	case t.introErr > 0:
		return r.finish(OutcomeRegressed, fmt.Sprintf("introduced %d new error(s); not presented", t.introErr))
	case t.cleared == 0:
		return r.finish(OutcomeNoFix, "no targeted violation was cleared")
	}
	r.res.Proposal = r.prop
	if t.cleared == len(r.targetFP) {
		return r.finish(OutcomeCleared, stopReason)
	}
	return r.finish(OutcomePartial, stopReason)
}

func itemIDs(v drc.Violation) []string {
	var ids []string
	for _, it := range v.Items {
		ids = append(ids, it.UUID)
	}
	return ids
}

func (r *run) task(targets []string) string {
	var lines []string
	for _, id := range targets {
		for _, v := range r.base.Violations {
			if v.ID == id {
				lines = append(lines, fmt.Sprintf("- [v:%s] %s (%s): %s; items %v", v.ID, v.Type, v.Category, v.Description, itemIDs(v)))
			}
		}
	}
	sort.Strings(lines)
	out := "Fix these DRC violations without introducing new errors:\n"
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
