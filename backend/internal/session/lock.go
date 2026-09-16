package session

import (
	"encoding/json"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// SetLockedParams is the client-facing (and replay-facing) shape for
// SET_LOCKED.
type SetLockedParams struct {
	Locked bool `json:"locked"`
}

// setLockedCommand is SET_LOCKED's Command implementation. Unlike
// editFieldsCommand (edit.go), which only ever changes an existing child's
// value text, toggling lock adds or removes a whole child node -- so this
// carries doc (not just the target node) to construct a fresh
// `(locked yes)` node on demand, since Command.Apply's signature has no
// Document parameter of its own.
type setLockedCommand struct {
	doc    *kicad.Document
	locked bool
}

func (c setLockedCommand) ActionName() string { return ActionSetLocked }

func (c setLockedCommand) Apply(footprint kicad.Node) (Command, error) {
	c.doc.SetFootprintLocked(footprint, c.locked)
	return setLockedCommand{doc: c.doc, locked: !c.locked}, nil
}

// setLockedResultParams reports a footprint's CURRENT lock state -- the
// SET_LOCKED counterpart to editObjectResultParams, used by Undo/Redo
// (resultParams) to report what a lock/unlock's inverse actually produced.
func setLockedResultParams(footprint kicad.Node) (json.RawMessage, error) {
	return json.Marshal(SetLockedParams{Locked: kicad.FootprintLocked(footprint)})
}

// SetLocked toggles a footprint's own (locked ...) attribute -- the one
// mutation allowed regardless of the footprint's current lock state.
// Deliberately does NOT share EditObject/DeleteObject's "refuse if already
// locked" check (edit.go:41-43, structural.go:184-186): locking an
// unlocked footprint and unlocking a locked one must both work, or there
// would be no way to ever undo a lock from this client.
func (s *Session) SetLocked(targetUUID string, locked bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
	}
	if node.Head() != "footprint" {
		return ErrNotAFootprint
	}

	inverse, err := (setLockedCommand{doc: s.Doc, locked: locked}).Apply(node)
	if err != nil {
		return err
	}
	s.recordFieldOverlayLocked(node, inverse)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, cmd: inverse})
	s.redoStack = nil
	s.DocVersion++
	return nil
}
