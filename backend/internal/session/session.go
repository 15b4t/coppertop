package session

import (
	"encoding/json"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// undoEntry pairs an inverse command with the footprint it targets. The
// spec's §5.1 pseudocode types the stacks as []Command, but a Command alone
// can't identify which footprint to apply itself to, so each stack entry
// carries the target UUID alongside the command.
type undoEntry struct {
	targetUUID string
	cmd        Command
}

// Session is the authoritative per-project state: the parsed document, the
// UUID index, doc_version, and the undo/redo stacks (§5.1). The write lease
// is not yet implemented (see package doc comment).
type Session struct {
	ID         string
	ProjectID  string
	Doc        *kicad.Document
	Index      kicad.Index
	DocVersion uint64

	mu        sync.RWMutex
	undoStack []undoEntry
	redoStack []undoEntry
}

// New builds a Session from a freshly parsed document, indexing every
// footprint by UUID (§5.3).
func New(id, projectID string, doc *kicad.Document) *Session {
	return &Session{
		ID:        id,
		ProjectID: projectID,
		Doc:       doc,
		Index:     kicad.BuildIndex(doc.Root),
	}
}

// Snapshot returns the current state serialized, and the doc_version it
// corresponds to, without writing anywhere -- the read-only counterpart to
// Save's internal serialize step, for callers (architecture Δ2's
// content-addressed save path) that need to own the write/verify logic
// themselves instead of going through Save's ObjectStore-shaped one.
func (s *Session) Snapshot() (serialized string, docVersion uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return kicad.Serialize(s.Doc), s.DocVersion
}

// Apply validates the target exists and isn't locked, applies cmd, and
// advances doc_version (§5.5). It does not append to session_commands or
// send ACK -- the caller must do the log write before acknowledging, per
// the fixed mutation order.
func (s *Session) Apply(targetUUID string, cmd Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	footprint, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
	}
	if kicad.FootprintLocked(footprint) {
		return ErrLocked
	}

	inverse, err := cmd.Apply(footprint)
	if err != nil {
		return err
	}

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, cmd: inverse})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// Undo applies the most recent inverse command, moving it to the redo
// stack, and advances doc_version. Unlike Apply (a client-initiated
// mutation, whose action/target/params the client already knows because it
// sent them), the caller has no way to know what UNDO actually changed
// without being told -- action and params report the resulting state
// (e.g. undoing a move reports ActionMoveComponent with the restored x/y)
// so the caller can build a real ACK/PATCH instead of an empty one the
// client can't act on.
func (s *Session) Undo() (targetUUID, action string, params json.RawMessage, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.undoStack) == 0 {
		return "", "", nil, ErrNothingToUndo
	}
	entry := s.undoStack[len(s.undoStack)-1]

	footprint, ok := s.Index[entry.targetUUID]
	if !ok {
		return "", "", nil, ErrUnknownTarget
	}
	redoCmd, err := entry.cmd.Apply(footprint)
	if err != nil {
		return "", "", nil, err
	}

	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	s.redoStack = append(s.redoStack, undoEntry{targetUUID: entry.targetUUID, cmd: redoCmd})
	s.DocVersion++

	action = entry.cmd.ActionName()
	params, err = resultParams(action, footprint)
	if err != nil {
		return "", "", nil, err
	}
	return entry.targetUUID, action, params, nil
}

// Redo re-applies the most recently undone command, moving it back to the
// undo stack, and advances doc_version. Same reporting rationale as Undo.
func (s *Session) Redo() (targetUUID, action string, params json.RawMessage, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.redoStack) == 0 {
		return "", "", nil, ErrNothingToRedo
	}
	entry := s.redoStack[len(s.redoStack)-1]

	footprint, ok := s.Index[entry.targetUUID]
	if !ok {
		return "", "", nil, ErrUnknownTarget
	}
	undoCmd, err := entry.cmd.Apply(footprint)
	if err != nil {
		return "", "", nil, err
	}

	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.undoStack = append(s.undoStack, undoEntry{targetUUID: entry.targetUUID, cmd: undoCmd})
	s.DocVersion++

	action = entry.cmd.ActionName()
	params, err = resultParams(action, footprint)
	if err != nil {
		return "", "", nil, err
	}
	return entry.targetUUID, action, params, nil
}

// resultParams reads a footprint's CURRENT state into the same parameter
// shape a client-initiated command of that action would have sent -- e.g.
// ActionMoveComponent reports the footprint's current x/y, exactly what
// MoveComponentParams carries in §6.5. Must be called with s.mu already
// held (both callers above hold it for the whole Undo/Redo call).
func resultParams(action string, footprint *kicad.Node) (json.RawMessage, error) {
	switch action {
	case ActionMoveComponent:
		x, y, _, err := kicad.AtPosition(footprint)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]float64{"x": x, "y": y})
	case ActionRotateComponent:
		_, _, angle, err := kicad.AtPosition(footprint)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]float64{"angle": angle})
	default: // ActionFlipComponent carries no parameters (§6.5)
		return json.RawMessage("{}"), nil
	}
}
