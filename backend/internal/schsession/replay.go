package schsession

import (
	"encoding/json"
	"fmt"
)

// ReplayEntry is one logged command, enough to reapply it deterministically
// -- identical shape/rationale to internal/session.ReplayEntry.
type ReplayEntry struct {
	Action     string
	TargetUUID string
	Params     json.RawMessage
}

// Replay reapplies entries against s in order.
func Replay(s *Session, entries []ReplayEntry) error {
	for _, e := range entries {
		if err := replayOne(s, e); err != nil {
			return fmt.Errorf("schsession: replay seq for action %s: %w", e.Action, err)
		}
	}
	return nil
}

func replayOne(s *Session, e ReplayEntry) error {
	switch e.Action {
	case ActionMoveSymbol:
		var p struct{ X, Y float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, MoveCommand{X: p.X, Y: p.Y})
	case ActionRotateSymbol:
		var p struct{ Angle float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, RotateCommand{Angle: p.Angle})
	case ActionMirrorSymbol:
		var p struct{ Axis string }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, MirrorCommand{Axis: p.Axis})
	case ActionCreateWire:
		var p CreateWireParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateWire(e.TargetUUID, p)
	case ActionCreateJunction:
		var p CreateJunctionParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateJunction(e.TargetUUID, p)
	case ActionCreateLabel:
		var p CreateLabelParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateLabel(e.TargetUUID, p)
	case ActionCreateNoConnect:
		var p CreateNoConnectParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateNoConnect(e.TargetUUID, p)
	case ActionCreateSymbol:
		// e.TargetUUID is the server-assigned identity already recorded
		// (Δ5) -- replay reuses it. Reference is always the originally
		// resolved value (auto-assigned or manual), recorded in the log's
		// own params, so replay never re-runs auto-annotation and risks a
		// different number than the original live call produced. Per-pin
		// placed-instance identities are NOT replayed exactly (same real,
		// disclosed gap CREATE_FOOTPRINT's own replay comment documents for
		// pad/fp_text sub-identities) -- CreateSymbol generates fresh ones
		// every call.
		var p CreateSymbolParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateSymbol(e.TargetUUID, p)
	case ActionDeleteObject:
		return s.DeleteObject(e.TargetUUID)
	case ActionEditObject:
		var p EditObjectParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.EditObject(e.TargetUUID, p)
	case ActionUndo:
		_, _, _, err := s.Undo()
		return err
	case ActionRedo:
		_, _, _, err := s.Redo()
		return err
	default:
		return fmt.Errorf("unknown action %q", e.Action)
	}
}
