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
