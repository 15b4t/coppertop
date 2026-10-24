package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

func bctx(t *testing.T) (*boardctx.Context, *session.Session) {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/boards/medium.kicad_pcb")
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(b))
	if err != nil {
		t.Fatal(err)
	}
	s := session.New("a", "a", doc)
	return &boardctx.Context{Snap: boardctx.Take(s)}, s
}

func call(id, name, args string) assistant.ToolCall {
	return assistant.ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}
}

func turn(content string, usage int, calls ...assistant.ToolCall) assistant.Response {
	return assistant.Response{Message: assistant.Message{Role: assistant.RoleAssistant, Content: content, ToolCalls: calls}, Usage: assistant.Usage{TokensIn: usage, TokensOut: 1}}
}

func TestAnalystToolsAreReadOnly(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range (&Analyst{}).Tools() {
		names[tool.Name] = true
	}
	for n := range names {
		for _, banned := range []string{"move", "create", "delete", "edit", "rotate", "flip", "lock", "apply", "merge"} {
			if strings.Contains(n, banned) {
				t.Errorf("analyst tool %q looks like a write tool", n)
			}
		}
	}
	if !names["board_summary"] || !names["drc_violations"] {
		t.Fatal("expected the read-only query tools")
	}
}

func TestAnswerWithValidCitation(t *testing.T) {
	bc, _ := bctx(t)
	id := bc.Snap.Components[0].ID
	m := &assistant.FakeModel{Script: []assistant.Response{
		turn("", 100, call("1", "board_summary", "{}")),
		turn("The board has components, e.g. [id:"+id+"].", 150),
	}}
	a := (&Analyst{Model: m}).Ask(context.Background(), bc, "what is on this board?")
	if a.Outcome != OutcomeAnswered || a.Unsourced || a.Hallucinated != 0 || len(a.Citations) != 1 || !a.Citations[0].Valid {
		t.Fatalf("%+v", a)
	}
	if a.ToolCalls != 1 || a.Iterations != 2 || a.Usage.TokensIn != 250 {
		t.Fatalf("accounting %+v", a)
	}
	// The tool result really went back to the model.
	last := m.Requests[1].Messages
	if last[len(last)-1].Role != assistant.RoleTool || !strings.Contains(last[len(last)-1].Content, `"components"`) {
		t.Fatalf("tool result not fed back: %+v", last[len(last)-1])
	}
	if m.Requests[0].System != SystemPrompt {
		t.Fatal("system prompt not sent")
	}
}

func TestHallucinatedAndMissingCitationsAreFlagged(t *testing.T) {
	bc, _ := bctx(t)
	m := &assistant.FakeModel{Script: []assistant.Response{turn("See [id:not-a-real-id] and [v:v99999].", 10)}}
	a := (&Analyst{Model: m}).Ask(context.Background(), bc, "q")
	if a.Hallucinated != 2 || !a.Unsourced {
		t.Fatalf("%+v", a)
	}
	m = &assistant.FakeModel{Script: []assistant.Response{turn("No evidence here.", 10)}}
	if a := (&Analyst{Model: m}).Ask(context.Background(), bc, "q"); !a.Unsourced || len(a.Citations) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestToolErrorsGoBackAsData(t *testing.T) {
	bc, _ := bctx(t)
	m := &assistant.FakeModel{Script: []assistant.Response{
		turn("", 1, call("1", "component_detail", `{"id":"R1"}`), call("2", "drc_violations", "{}"), call("3", "no_such_tool", "{}")),
		turn("could not check.", 1),
	}}
	a := (&Analyst{Model: m}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeAnswered || a.ToolCalls != 3 {
		t.Fatalf("%+v", a)
	}
	for _, msg := range m.Requests[1].Messages[2:] {
		if !strings.Contains(msg.Content, `"error"`) {
			t.Errorf("tool error should be returned as {error}: %s", msg.Content)
		}
	}
}

func TestIterationCeilingStopsLoopingModel(t *testing.T) {
	bc, _ := bctx(t)
	var script []assistant.Response
	for i := 0; i < 20; i++ {
		script = append(script, turn("", 1, call("x", "board_summary", "{}")))
	}
	m := &assistant.FakeModel{Script: script}
	a := (&Analyst{Model: m, Ceilings: budget.Ceilings{MaxIterations: 3}}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeStoppedCeiling || a.StopReason != string(budget.CeilIterations) || len(m.Requests) != 3 {
		t.Fatalf("%+v requests=%d", a, len(m.Requests))
	}
}

func TestToolCallCeiling(t *testing.T) {
	bc, _ := bctx(t)
	m := &assistant.FakeModel{Script: []assistant.Response{turn("", 1, call("1", "board_summary", "{}"), call("2", "board_summary", "{}"))}}
	a := (&Analyst{Model: m, Ceilings: budget.Ceilings{MaxToolCalls: 1}}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeStoppedCeiling || a.StopReason != string(budget.CeilToolCalls) {
		t.Fatalf("%+v", a)
	}
}

func TestTokenCeiling(t *testing.T) {
	bc, _ := bctx(t)
	m := &assistant.FakeModel{Script: []assistant.Response{turn("", 1000, call("1", "board_summary", "{}")), turn("never", 1)}}
	a := (&Analyst{Model: m, Ceilings: budget.Ceilings{MaxTokens: 500}}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeStoppedCeiling || a.StopReason != string(budget.CeilTokens) {
		t.Fatalf("%+v", a)
	}
}

type flaky struct {
	fails int
	err   error
	n     int
	inner assistant.Model
}

func (f *flaky) ID() string { return "flaky" }
func (f *flaky) Generate(ctx context.Context, r assistant.Request) (assistant.Response, error) {
	f.n++
	if f.n <= f.fails {
		return assistant.Response{}, f.err
	}
	return f.inner.Generate(ctx, r)
}

func TestRetriesRetryableOnly(t *testing.T) {
	bc, _ := bctx(t)
	ok := &assistant.FakeModel{Script: []assistant.Response{turn("fine", 1)}}
	f := &flaky{fails: 2, err: &assistant.Error{Class: assistant.ErrClassRateLimited, Err: errors.New("429")}, inner: ok}
	a := (&Analyst{Model: f, RetryBackoff: time.Nanosecond}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeAnswered || f.n != 3 {
		t.Fatalf("%+v calls=%d", a, f.n)
	}
	f = &flaky{fails: 5, err: &assistant.Error{Class: assistant.ErrClassAuth, Err: errors.New("no")}, inner: ok}
	a = (&Analyst{Model: f, RetryBackoff: time.Nanosecond}).Ask(context.Background(), bc, "q")
	if a.Outcome != OutcomeModelError || f.n != 1 || a.StopReason != string(assistant.ErrClassAuth) {
		t.Fatalf("auth must not retry: %+v calls=%d", a, f.n)
	}
}

func TestCancelledContext(t *testing.T) {
	bc, _ := bctx(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := (&Analyst{Model: &assistant.FakeModel{Script: []assistant.Response{turn("x", 1)}}}).Ask(ctx, bc, "q")
	if a.Outcome != OutcomeCancelled && a.Outcome != OutcomeModelError {
		t.Fatalf("%+v", a)
	}
}

// The model call must happen with no session lock held: mutate the session from inside Generate.
func TestNoSessionLockDuringModelCall(t *testing.T) {
	bc, s := bctx(t)
	var fp string
	for _, c := range bc.Snap.Components {
		if !c.Locked {
			fp = c.ID
			break
		}
	}
	done := make(chan error, 1)
	m := modelFunc(func() {
		go func() { done <- s.Apply(fp, session.MoveCommand{X: 1, Y: 1}) }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("mutation inside Generate: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("session lock held during model call")
		}
	})
	_ = (&Analyst{Model: m}).Ask(context.Background(), bc, "q")
}

type modelFunc func()

func (f modelFunc) ID() string { return "f" }
func (f modelFunc) Generate(context.Context, assistant.Request) (assistant.Response, error) {
	f()
	return turn("done", 1), nil
}
