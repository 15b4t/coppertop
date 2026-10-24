// Package agent runs the assistant's model loops. This file is Track B: the analysis-only assistant. It has
// read-only context tools and no way to write: there is no ops registry, proposal or session in its inputs,
// so it cannot change a board (a test asserts its tool list). Answers must cite evidence; every cited id is
// checked against the real board and DRC report, and answers with no valid citation are flagged unsourced.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
)

// Outcome of a run.
type Outcome string

// Run outcomes.
const (
	OutcomeAnswered       Outcome = "answered"
	OutcomeStoppedCeiling Outcome = "stopped_ceiling"
	OutcomeModelError     Outcome = "model_error"
	OutcomeCancelled      Outcome = "cancelled"
)

// SystemPrompt is the analyst role's instructions. Generation and verification stay in separate contexts
// (agent contract 3.6); this role only analyses.
const SystemPrompt = `You are a PCB design review assistant embedded in a browser PCB editor. You can only READ the board through tools; you cannot change it.

Rules:
- Use the tools to look things up. Never guess numbers, net names, counts or positions: query them.
- Refer to objects only by their id from the tools, never by reference designator alone. Cite evidence inline: write [id:<object id>] for a component, trace, via or zone, and [v:<violation id>] for a DRC violation, exactly as the tools returned them.
- Connectivity and "unrouted" facts come only from DRC results (drc_violations with category unrouted), never from your own reading of geometry.
- Real DRC is the authority. Say what DRC reports; do not claim the board is correct or manufacturable beyond that. If no DRC report is attached, say so.
- If you could not determine something, say what you could not check and why.
- Be concise.`

// Citation is one id the answer cited and whether it exists on the board / in the report.
type Citation struct {
	Kind  string `json:"kind"` // "object" | "violation"
	ID    string `json:"id"`
	Valid bool   `json:"valid"`
}

// Answer is an analysis run's result.
type Answer struct {
	Text         string          `json:"text"`
	Citations    []Citation      `json:"citations"`
	Unsourced    bool            `json:"unsourced"` // no valid citation: show with a warning
	Hallucinated int             `json:"hallucinated_ids"`
	Outcome      Outcome         `json:"outcome"`
	StopReason   string          `json:"stop_reason,omitempty"`
	Usage        assistant.Usage `json:"usage"`
	ToolCalls    int             `json:"tool_calls"`
	Iterations   int             `json:"iterations"`
	Wall         time.Duration   `json:"wall"`
	Model        string          `json:"model"`
}

// Analyst answers questions about a board.
type Analyst struct {
	Model    assistant.Model
	Ceilings budget.Ceilings
	// RetryBackoff is the pause before retrying a retryable model error (default 1s); up to 2 retries.
	RetryBackoff time.Duration
	// OnToolCall, if set, is told each tool the model calls (for streaming progress to the user). It must not block.
	OnToolCall func(name string)
}

// Tools is exactly the analyst's tool list: read-only queries.
func (a *Analyst) Tools() []assistant.ToolSpec { return boardctx.Tools() }

var citeRe = regexp.MustCompile(`\[(id|v):([^\]\s]+)\]`)

// Ask runs one question over bc to completion, a ceiling or an error. The caller must not hold any session
// lock: bc is an immutable snapshot, and this is where the LLM calls happen.
func (a *Analyst) Ask(ctx context.Context, bc *boardctx.Context, question string) Answer {
	meter, ctx, cancel := budget.NewMeter(ctx, a.Ceilings)
	defer cancel()

	ans := Answer{Model: a.Model.ID()}
	finish := func(o Outcome, reason string) Answer {
		t := meter.Totals()
		ans.Outcome, ans.StopReason = o, reason
		ans.Usage, ans.ToolCalls, ans.Iterations, ans.Wall = t.Usage, t.ToolCalls, t.Iterations, t.Wall
		return ans
	}

	msgs := []assistant.Message{{Role: assistant.RoleUser, Content: question}}
	for {
		if err := meter.Iteration(); err != nil {
			return a.stopped(finish, err)
		}
		resp, err := a.generate(ctx, assistant.Request{System: SystemPrompt, Messages: msgs, Tools: a.Tools()})
		if err != nil {
			if ctx.Err() != nil {
				if meter.Expired() {
					return finish(OutcomeStoppedCeiling, string(budget.CeilWallClock))
				}
				return finish(OutcomeCancelled, ctx.Err().Error())
			}
			return finish(OutcomeModelError, string(assistant.ClassOf(err)))
		}
		meter.AddUsage(resp.Usage)
		msgs = append(msgs, resp.Message)

		if len(resp.Message.ToolCalls) == 0 {
			ans.Text = resp.Message.Content
			ans.Citations, ans.Hallucinated = checkCitations(ans.Text, bc)
			ans.Unsourced = true
			for _, c := range ans.Citations {
				if c.Valid {
					ans.Unsourced = false
				}
			}
			return finish(OutcomeAnswered, "")
		}
		for _, tc := range resp.Message.ToolCalls {
			if err := meter.ToolCall(); err != nil {
				return a.stopped(finish, err)
			}
			if a.OnToolCall != nil {
				a.OnToolCall(tc.Name)
			}
			out, err := bc.Call(tc.Name, tc.Args)
			var content string
			if err != nil {
				b, _ := json.Marshal(map[string]string{"error": err.Error()})
				content = string(b)
			} else {
				content = string(out)
			}
			msgs = append(msgs, assistant.Message{Role: assistant.RoleTool, ToolCallID: tc.ID, ToolName: tc.Name, Content: content})
		}
	}
}

func (a *Analyst) stopped(finish func(Outcome, string) Answer, err error) Answer {
	var ce *budget.CeilingError
	if errors.As(err, &ce) {
		return finish(OutcomeStoppedCeiling, string(ce.Which))
	}
	return finish(OutcomeModelError, err.Error())
}

func (a *Analyst) generate(ctx context.Context, req assistant.Request) (assistant.Response, error) {
	backoff := a.RetryBackoff
	if backoff == 0 {
		backoff = time.Second
	}
	var resp assistant.Response
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		resp, err = a.Model.Generate(ctx, req)
		var ae *assistant.Error
		if err == nil || !errors.As(err, &ae) || !ae.Retryable() || attempt == 2 {
			return resp, err
		}
		select {
		case <-ctx.Done():
			return resp, ctx.Err()
		case <-time.After(backoff * time.Duration(attempt+1)):
		}
	}
	return resp, err
}

// checkCitations extracts [id:..]/[v:..] citations (deduplicated, in order of first appearance) and checks
// each against the snapshot and DRC report. The second result counts cited ids that do not exist.
func checkCitations(text string, bc *boardctx.Context) ([]Citation, int) {
	return checkCitationsIn(text, bc.Snap, bc.DRC)
}

func checkCitationsIn(text string, snap *boardctx.Snapshot, report *drc.Report) ([]Citation, int) {
	known := map[string]bool{}
	for _, c := range snap.Components {
		known[c.ID] = true
	}
	for _, x := range snap.Segments {
		known[x.ID] = true
	}
	for _, x := range snap.Vias {
		known[x.ID] = true
	}
	for _, x := range snap.Zones {
		known[x.ID] = true
	}
	viol := map[string]bool{}
	if report != nil {
		for _, v := range report.Violations {
			viol[v.ID] = true
		}
	}
	seen := map[string]bool{}
	var out []Citation
	bad := 0
	for _, m := range citeRe.FindAllStringSubmatch(text, -1) {
		key := m[1] + ":" + m[2]
		if seen[key] {
			continue
		}
		seen[key] = true
		c := Citation{ID: m[2]}
		if m[1] == "id" {
			c.Kind, c.Valid = "object", known[m[2]]
		} else {
			c.Kind, c.Valid = "violation", viol[m[2]]
		}
		if !c.Valid {
			bad++
		}
		out = append(out, c)
	}
	return out, bad
}

func (a Answer) String() string {
	return fmt.Sprintf("%s (%d tool calls, %d iterations)", a.Outcome, a.ToolCalls, a.Iterations)
}
