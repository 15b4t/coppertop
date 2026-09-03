package schsession

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// undoEntry is one entry on the undo/redo stack -- identical shape/rationale
// to internal/session's own undoEntry.
type undoEntry struct {
	targetUUID string
	cmd        Command
	structural *structuralOp
}

// Session is the authoritative per-project schematic state.
type Session struct {
	ID         string
	ProjectID  string
	Doc        *kicad.Document
	Index      kicad.Index
	DocVersion uint64

	// ProjectName fills newly-created symbol instances' own
	// `(instances (project "..." ...))` label -- see
	// kicad.NewSymbolInstanceParams.ProjectName's doc comment for why this
	// is this platform's own project ID, not a guessed KiCad project name.
	ProjectName string

	mu        sync.RWMutex
	undoStack []undoEntry
	redoStack []undoEntry
}

// New builds a Session from a freshly parsed schematic document.
func New(id, projectID string, doc *kicad.Document) *Session {
	return &Session{
		ID:          id,
		ProjectID:   projectID,
		ProjectName: projectID,
		Doc:         doc,
		Index:       kicad.BuildSchematicIndex(doc.Root()),
	}
}

// rootSheetUUID returns this document's own root `(uuid ...)` value --
// real KiCad paths every placed symbol instance's own `(instances (project
// ... (path "/<this>" ...)))` by it, even in a single-sheet document (see
// kicad.NewSymbolInstance's own doc comment for the real evidence this was
// verified against). Must be called with s.mu already held (all current
// callers are Create* methods, which hold it for their whole call).
func (s *Session) rootSheetUUID() string {
	u := s.Doc.Root().Child("uuid")
	if u.IsNil() || u.NumChildren() < 2 {
		return ""
	}
	return kicad.AtomValue(u.ChildAt(1))
}

// Snapshot returns the current state serialized, and the doc_version it
// corresponds to, without writing anywhere.
func (s *Session) Snapshot() (serialized string, docVersion uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return kicad.Serialize(s.Doc), s.DocVersion
}

// Apply validates the target exists and is actually a symbol instance
// (MOVE_SYMBOL/ROTATE_SYMBOL/MIRROR_SYMBOL are only ever valid against
// one), applies cmd, and advances doc_version.
func (s *Session) Apply(targetUUID string, cmd Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok || node.Head() != "symbol" {
		return ErrUnknownTarget
	}

	inverse, err := cmd.Apply(node)
	if err != nil {
		return err
	}

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, cmd: inverse})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// Undo applies the most recent inverse entry, moving it to the redo stack.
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
// undo stack.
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

// ClearUndoHistory discards both stacks -- schsession's counterpart of
// session.Session.ClearUndoHistory (see that method's doc comment for the
// real ISS-07 cross-session undo-scoping bug this closes); called on a
// write-lease handoff (ws.SchematicRouter.Attach).
func (s *Session) ClearUndoHistory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.undoStack = nil
	s.redoStack = nil
}

func (s *Session) applyEntryLocked(entry undoEntry) (reverse undoEntry, action, targetUUID string, params json.RawMessage, err error) {
	if entry.structural != nil {
		return s.applyStructuralLocked(entry)
	}

	node, ok := s.Index[entry.targetUUID]
	if !ok {
		return undoEntry{}, "", "", nil, ErrUnknownTarget
	}
	redoCmd, err := entry.cmd.Apply(node)
	if err != nil {
		return undoEntry{}, "", "", nil, err
	}
	s.DocVersion++

	action = entry.cmd.ActionName()
	params, err = resultParams(action, node)
	if err != nil {
		return undoEntry{}, "", "", nil, err
	}
	return undoEntry{targetUUID: entry.targetUUID, cmd: redoCmd}, action, entry.targetUUID, params, nil
}

// RollbackKind selects which of Session's mutation shapes just ran --
// identical rationale to internal/session.RollbackKind.
type RollbackKind int

// The three RollbackKind values, identical rationale to
// internal/session.RollbackKind's own three.
const (
	RollbackForward RollbackKind = iota
	RollbackUndo
	RollbackRedo
)

// RollbackLastMutation undoes the single most recent mutation as if the
// request that caused it had never been made -- identical contract and
// precondition to internal/session.Session.RollbackLastMutation (see that
// method's doc comment; this package's own ws.SchematicRouter holds the
// same "one router per Session, whole-request lock held throughout"
// guarantee).
func (s *Session) RollbackLastMutation(kind RollbackKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch kind {
	case RollbackForward:
		if len(s.undoStack) == 0 {
			return fmt.Errorf("schsession: no mutation to roll back")
		}
		entry := s.undoStack[len(s.undoStack)-1]
		if _, _, _, _, err := s.applyEntryLocked(entry); err != nil {
			return err
		}
		s.undoStack = s.undoStack[:len(s.undoStack)-1]
		s.DocVersion -= 2
		return nil

	case RollbackUndo:
		if len(s.redoStack) == 0 {
			return fmt.Errorf("schsession: no undo to roll back")
		}
		entry := s.redoStack[len(s.redoStack)-1]
		reverse, _, _, _, err := s.applyEntryLocked(entry)
		if err != nil {
			return err
		}
		s.redoStack = s.redoStack[:len(s.redoStack)-1]
		s.undoStack = append(s.undoStack, reverse)
		s.DocVersion -= 2
		return nil

	case RollbackRedo:
		if len(s.undoStack) == 0 {
			return fmt.Errorf("schsession: no redo to roll back")
		}
		entry := s.undoStack[len(s.undoStack)-1]
		reverse, _, _, _, err := s.applyEntryLocked(entry)
		if err != nil {
			return err
		}
		s.undoStack = s.undoStack[:len(s.undoStack)-1]
		s.redoStack = append(s.redoStack, reverse)
		s.DocVersion -= 2
		return nil

	default:
		return fmt.Errorf("schsession: unknown rollback kind %d", kind)
	}
}

// resultParams reads a node's CURRENT state into the same parameter shape
// a client-initiated command of that action would have sent -- identical
// rationale to internal/session's own resultParams.
func resultParams(action string, node kicad.Node) (json.RawMessage, error) {
	switch action {
	case ActionMoveSymbol:
		x, y, _, err := kicad.AtPosition(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]float64{"x": x, "y": y})
	case ActionRotateSymbol:
		_, _, angle, err := kicad.AtPosition(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]float64{"angle": angle})
	case ActionMirrorSymbol:
		axis := ""
		if m := node.Child("mirror"); !m.IsNil() && m.NumChildren() >= 2 {
			axis = m.ChildAt(1).Raw()
		}
		return json.Marshal(map[string]string{"axis": axis})
	case ActionEditObject:
		return editObjectResultParams(node)
	default:
		return json.RawMessage("{}"), nil
	}
}
