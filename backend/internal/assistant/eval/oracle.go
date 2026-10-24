package eval

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
)

// ScriptedModel is an assistant.Model that applies a fixed op list, asks for a DRC check, then stops with a
// summary citing the ops' targets. It validates the harness and the proposer's gates deterministically in CI.
// It is NOT an AI: results obtained with it say nothing about model quality and must never be reported as such.
type ScriptedModel struct {
	Name string
	Ops  []ops.Op
	turn int
}

// ID implements assistant.Model.
func (m *ScriptedModel) ID() string {
	if m.Name != "" {
		return m.Name
	}
	return "scripted/oracle"
}

// Generate implements assistant.Model.
func (m *ScriptedModel) Generate(ctx context.Context, _ assistant.Request) (assistant.Response, error) {
	if err := ctx.Err(); err != nil {
		return assistant.Response{}, err
	}
	m.turn++
	usage := assistant.Usage{TokensIn: 100, TokensOut: 10}
	switch m.turn {
	case 1:
		var calls []assistant.ToolCall
		for i, op := range m.Ops {
			args, _ := json.Marshal(map[string]any{"target": op.Target, "params": op.Params})
			if op.Target == "" {
				args, _ = json.Marshal(map[string]any{"params": op.Params})
			}
			calls = append(calls, assistant.ToolCall{ID: fmt.Sprintf("op%d", i), Name: op.Name, Args: args})
		}
		calls = append(calls, assistant.ToolCall{ID: "chk", Name: "check_drc", Args: json.RawMessage(`{}`)})
		return assistant.Response{Message: assistant.Message{Role: assistant.RoleAssistant, ToolCalls: calls}, Usage: usage}, nil
	default:
		txt := "Applied the scripted edits."
		for _, op := range m.Ops {
			if op.Target != "" {
				txt += " [id:" + op.Target + "]"
				break
			}
		}
		return assistant.Response{Message: assistant.Message{Role: assistant.RoleAssistant, Content: txt}, Usage: usage}, nil
	}
}
