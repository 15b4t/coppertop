package session

import (
	"encoding/json"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// undoEntry is one entry on the undo/redo stack. Exactly one of cmd or
// structural is set: cmd is Phase 1's original atom-level edit against an
// existing footprint (MOVE/ROTATE/FLIP) -- the spec's §5.1 pseudocode types
// the stacks as []Command, but a Command alone can't identify which
// footprint to apply itself to, so each entry also carries the target
// UUID; structural is Phase 2's node insertion/removal (CREATE_TRACE/
// CREATE_VIA/DELETE_OBJECT, architecture Δ1), a fundamentally different
// shape of inverse since it changes the tree's shape rather than an
// existing node's field values (see structural.go).
type undoEntry struct {
	targetUUID string
	cmd        Command
	structural *structuralOp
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
// footprint, segment, and via by UUID (§5.3; architecture Δ1 extends the
// index beyond footprints for the object lifecycle protocol's generic
// DELETE_OBJECT/EDIT_OBJECT).
func New(id, projectID string, doc *kicad.Document) *Session {
	return &Session{
		ID:        id,
		ProjectID: projectID,
		Doc:       doc,
		Index:     kicad.BuildFullIndex(doc.Root()),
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

// Apply validates the target exists, is actually a footprint (MOVE/ROTATE/
// FLIP are only ever valid against one -- a via also has its own (at ...)
// node, so without this check a MOVE_COMPONENT sent against a via's UUID
// would silently succeed at the wrong semantic, architecture Δ1), and isn't
// locked, applies cmd, and advances doc_version (§5.5). It does not append
// to session_commands or send ACK -- the caller must do the log write
// before acknowledging, per the fixed mutation order.
func (s *Session) Apply(targetUUID string, cmd Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	footprint, ok := s.Index[targetUUID]
	if !ok || footprint.Head() != "footprint" {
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

// Undo applies the most recent inverse entry (whichever kind it is; see
// undoEntry), moving it to the redo stack, and advances doc_version.
// Unlike Apply (a client-initiated mutation, whose action/target/params the
// client already knows because it sent them), the caller has no way to
// know what UNDO actually changed without being told -- action and params
// report the resulting state (e.g. undoing a move reports
// ActionMoveComponent with the restored x/y; undoing a create reports
// ActionDeleteObject) so the caller can build a real ACK/PATCH instead of
// an empty one the client can't act on.
func (s *Session) Undo() (targetUUID, action string, params json.RawMessage, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.undoStack) == 0 {
		return "", "", nil, ErrNothingToUndo
	}
	entry := s.undoStack[len(s.undoStack)-1]

	reverse, action, targetUUID, params, err := s.applyEntryLocked(entry)
	if err != nil {
		return "", "", nil, err
	}
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	s.redoStack = append(s.redoStack, reverse)
	return targetUUID, action, params, nil
}

// Redo re-applies the most recently undone entry, moving it back to the
// undo stack, and advances doc_version. Same reporting rationale as Undo.
func (s *Session) Redo() (targetUUID, action string, params json.RawMessage, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.redoStack) == 0 {
		return "", "", nil, ErrNothingToRedo
	}
	entry := s.redoStack[len(s.redoStack)-1]

	reverse, action, targetUUID, params, err := s.applyEntryLocked(entry)
	if err != nil {
		return "", "", nil, err
	}
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.undoStack = append(s.undoStack, reverse)
	return targetUUID, action, params, nil
}

// applyEntryLocked applies entry and returns the entry that would reverse
// THIS application (so Undo and Redo can share this), plus what to report.
// Must be called with s.mu already held.
func (s *Session) applyEntryLocked(entry undoEntry) (reverse undoEntry, action, targetUUID string, params json.RawMessage, err error) {
	if entry.structural != nil {
		return s.applyStructuralLocked(entry)
	}

	footprint, ok := s.Index[entry.targetUUID]
	if !ok {
		return undoEntry{}, "", "", nil, ErrUnknownTarget
	}
	redoCmd, err := entry.cmd.Apply(footprint)
	if err != nil {
		return undoEntry{}, "", "", nil, err
	}
	s.DocVersion++

	action = entry.cmd.ActionName()
	params, err = resultParams(action, footprint)
	if err != nil {
		return undoEntry{}, "", "", nil, err
	}
	return undoEntry{targetUUID: entry.targetUUID, cmd: redoCmd}, action, entry.targetUUID, params, nil
}

// resultParams reads a footprint's CURRENT state into the same parameter
// shape a client-initiated command of that action would have sent -- e.g.
// ActionMoveComponent reports the footprint's current x/y, exactly what
// MoveComponentParams carries in §6.5. Must be called with s.mu already
// held (both callers above hold it for the whole Undo/Redo call).
func resultParams(action string, footprint kicad.Node) (json.RawMessage, error) {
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
	case ActionEditObject:
		return editObjectResultParams(footprint)
	default: // ActionFlipComponent carries no parameters (§6.5)
		return json.RawMessage("{}"), nil
	}
}
