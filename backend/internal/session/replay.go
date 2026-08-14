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
		// server-assigned identity) but CreateFootprint still generates
		// fresh sub-element (pad/fp_text) identities every call --
		// footprintlib.Instantiate never persists those, so they were never
		// recorded in session_commands to replay exactly. This is a real,
		// accepted gap: a footprint reconstructed via replay has the same
		// top-level UUID as the original but different pad/text UUIDs.
		// Nothing in this project keys a mutation or selection by a pad's
		// own identity today (architecture §5.3's UUID-is-identity rule
		// governs footprint/segment/via -- Phase 2's Index never indexes a
		// footprint's sub-elements individually), so this doesn't yet break
		// anything observable, but it's a genuine deviation from "replay
		// reconstructs the identical tree" and should be revisited if a
		// future feature (e.g. per-pad selection) ever needs pad identity
		// to survive a crash-recovery replay.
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
		return s.CreateZone(e.TargetUUID, p)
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
