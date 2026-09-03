package session

import (
	"encoding/json"
	"fmt"
)

// ReplayEntry is one logged command, enough to reapply it deterministically
// (§5.6). It mirrors store.LoggedCommand but session doesn't import store
// (same domain/infra split as with ws -- see package doc comment), so
// callers convert.
type ReplayEntry struct {
	Action     string
	TargetUUID string
	Params     json.RawMessage
}

// Replay reapplies entries against s in order, exactly reproducing the
// doc_version and AST state a live session would have reached applying the
// same commands one at a time. Recovery is: re-parse the immutable source
// (or latest saved revision) into a fresh Session, then Replay the
// session_commands log to reach the recorded doc_version (§5.6).
func Replay(s *Session, entries []ReplayEntry) error {
	for _, e := range entries {
		if err := replayOne(s, e); err != nil {
			return fmt.Errorf("session: replay seq for action %s: %w", e.Action, err)
		}
	}
	return nil
}

func replayOne(s *Session, e ReplayEntry) error {
	switch e.Action {
	case ActionMoveComponent:
		var p struct{ X, Y float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, MoveCommand{X: p.X, Y: p.Y})
	case ActionRotateComponent:
		var p struct{ Angle float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, RotateCommand{Angle: p.Angle})
	case ActionFlipComponent:
		return s.Apply(e.TargetUUID, FlipCommand{})
	case ActionCreateTrace:
		// e.TargetUUID is the server-assigned identity already recorded at
		// the time this was first applied (architecture Δ1) -- replay
		// reuses it rather than generating a fresh one, so the
		// reconstructed tree is byte-identical to the original.
		var p CreateSegmentParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateSegment(e.TargetUUID, p)
	case ActionCreateVia:
		var p CreateViaParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateVia(e.TargetUUID, p)
	case ActionCreateFootprint:
		// Replay reuses e.TargetUUID (the footprint's own originally
		// server-assigned identity); CreateFootprint's sub-element
		// (pad/fp_text) identities are derived from that same UUID
		// (kicad.NewDeterministicUUID, restyleSubElementIdentities), not
		// randomly generated, so replay reproduces the exact same
		// sub-element UUIDs the original live call did. Previously these
		// were random per call (footprintlib.Instantiate never persists
		// them), which silently broke reconstructRevision's byte-for-byte
		// verification (cmd/server/handlers.go) for any project containing a
		// session-created footprint -- fixed, not merely disclosed, per
		// kicad.NewDeterministicUUID's own doc comment.
		var p CreateFootprintParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateFootprint(e.TargetUUID, p)
	case ActionCreateZone:
		// Same real, disclosed limitation as CREATE_FOOTPRINT's replay: this
		// re-runs Fill() against whatever vias/segments exist in the
		// document AT REPLAY TIME, which is deterministic to the extent
		// replay always reaches the same intermediate board states in the
		// same order (true for the linear session_commands log this
		// replays), but the recomputed filled_polygon is not captured from
		// -- and therefore cannot verify byte-exact against -- the original
		// live call's own computed fill the way segment/via fields do.
		var p CreateZoneParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		// Replay only needs to reconstruct the document; the degraded flag
		// this call recomputes is not re-persisted here (the original
		// live call already recorded it in this same log row's params_json,
		// see applyLocked/Fix 3) and replay does not append new log rows.
		_, err := s.CreateZone(e.TargetUUID, p)
		return err
	case ActionCreateGraphic:
		var p CreateGraphicParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateGraphic(e.TargetUUID, p)
	case ActionCreateText:
		var p CreateTextParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateText(e.TargetUUID, p)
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
