package session

import (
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

// Apply validates the target exists, applies cmd, and advances doc_version
// (§5.5). It does not append to session_commands or send ACK -- the caller
// must do the log write before acknowledging, per the fixed mutation order.
func (s *Session) Apply(targetUUID string, cmd Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	footprint, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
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
// stack, and advances doc_version. It returns the target UUID so the
// caller can build the PATCH broadcast.
func (s *Session) Undo() (targetUUID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.undoStack) == 0 {
		return "", ErrNothingToUndo
	}
	entry := s.undoStack[len(s.undoStack)-1]

	footprint, ok := s.Index[entry.targetUUID]
	if !ok {
		return "", ErrUnknownTarget
	}
	redoCmd, err := entry.cmd.Apply(footprint)
	if err != nil {
		return "", err
	}

	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	s.redoStack = append(s.redoStack, undoEntry{targetUUID: entry.targetUUID, cmd: redoCmd})
	s.DocVersion++
	return entry.targetUUID, nil
}

// Redo re-applies the most recently undone command, moving it back to the
// undo stack, and advances doc_version.
func (s *Session) Redo() (targetUUID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.redoStack) == 0 {
		return "", ErrNothingToRedo
	}
	entry := s.redoStack[len(s.redoStack)-1]

	footprint, ok := s.Index[entry.targetUUID]
	if !ok {
		return "", ErrUnknownTarget
	}
	undoCmd, err := entry.cmd.Apply(footprint)
	if err != nil {
		return "", err
	}

	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.undoStack = append(s.undoStack, undoEntry{targetUUID: entry.targetUUID, cmd: undoCmd})
	s.DocVersion++
	return entry.targetUUID, nil
}
