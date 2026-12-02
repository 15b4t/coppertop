package session

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// undoEntry is one entry on the undo/redo stack. Exactly one of cmd or
// structural is set: cmd is Phase 1's original atom-level edit against an
// existing footprint (MOVE/ROTATE/FLIP) -- the original spec's pseudocode
// typed the stacks as []Command, but a Command alone can't identify which
// footprint to apply itself to, so each entry also carries the target
// UUID; structural is Phase 2's node insertion/removal (CREATE_TRACE/
// CREATE_VIA/DELETE_OBJECT, see docs/architecture/session-and-protocol.md's
// "The object lifecycle protocol"), a fundamentally different
// shape of inverse since it changes the tree's shape rather than an
// existing node's field values (see structural.go).
type undoEntry struct {
	targetUUID string
	cmd        Command
	structural *structuralOp
}

// Session is the authoritative per-project state: the parsed document, the
// UUID index, doc_version, and the undo/redo stacks. The write lease
// is not yet implemented (see package doc comment).
type Session struct {
	ID         string
	ProjectID  string
	Doc        *kicad.Document
	Index      kicad.Index
	NetTable   *kicad.NetTable
	DocVersion uint64

	mu        sync.RWMutex
	undoStack []undoEntry
	redoStack []undoEntry

	// baseSnap/acc are R-AI-3's dual-write bookkeeping (the original planning notes
	// phase_06.md): an independent, immutable snapshot of the document
	// (baseSnap) plus a staging area for equivalent overlay entries (acc),
	// kept alongside the live arena mutation this package has always done.
	// Neither is read by anything in this file except OverlaySnapshot/
	// rebaseOverlayLocked/the record* hooks (overlay_base.go,
	// overlay_accumulator.go, overlay_hooks.go) -- every existing method's
	// behavior is unchanged.
	baseSnap baseSnapshot
	acc      *overlayAccumulator
}

// New builds a Session from a freshly parsed document, indexing every
// footprint, segment, and via by UUID
// (docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label"; the index extends beyond footprints for the
// object lifecycle protocol's generic
// DELETE_OBJECT/EDIT_OBJECT), and building this document's net table once
// (kicad.BuildNetTable) so every net-bearing read/write for this session's
// lifetime -- view assembly, CREATE_TRACE/CREATE_VIA/CREATE_ZONE, zone-fill
// obstacle matching -- shares one consistent numbering, whether the
// document uses KiCad's pre-v10 numeric net codes or v10's name-only ones.
func New(id, projectID string, doc *kicad.Document) *Session {
	return &Session{
		ID:        id,
		ProjectID: projectID,
		Doc:       doc,
		Index:     kicad.BuildFullIndex(doc.Root()),
		NetTable:  kicad.BuildNetTable(doc.Root()),
		baseSnap:  newBaseSnapshot(doc),
		acc:       newOverlayAccumulator(),
	}
}

// OverlaySnapshot returns the current dual-write state: an immutable Base
// (independent of the live, still-mutating s.Doc) plus an Overlay of every
// field patch/tombstone/created subtree recorded against it since the last
// rebase (session creation, Compact, or one of the two edit shapes
// overlay.FieldPatch can't express -- see overlay_hooks.go). Serializing
// the two together (overlay.Serialize) must always reproduce exactly
// kicad.Serialize(s.Doc) -- this is what overlay_fidelity_test.go checks
// after every mutation, and what R-AI-4's AI-proposal work (not built here)
// will call to get a real base to layer its own, independent overlay over.
func (s *Session) OverlaySnapshot() (overlay.Base, overlay.Overlay) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseSnap.base, s.acc.snapshot()
}

// Snapshot returns the current state serialized, and the doc_version it
// corresponds to, without writing anywhere -- the read-only counterpart to
// Save's internal serialize step, for callers (see
// docs/architecture/storage-and-revisions.md's content-addressed save
// path) that need to own the write/verify logic
// themselves instead of going through Save's ObjectStore-shaped one.
func (s *Session) Snapshot() (serialized string, docVersion uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return kicad.Serialize(s.Doc), s.DocVersion
}

// Apply validates the target exists, is actually a footprint (MOVE/ROTATE/
// FLIP are only ever valid against one -- a via also has its own (at ...)
// node, so without this check a MOVE_COMPONENT sent against a via's UUID
// would silently succeed at the wrong semantic), and isn't
// locked, applies cmd, and advances doc_version (see
// docs/architecture/session-and-protocol.md's "Mutation order is fixed, and
// the order matters"). It does not append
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
	s.recordFieldOverlayLocked(footprint, inverse)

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

// ClearUndoHistory discards both stacks -- called on a real write-lease
// handoff (ISS-07: ws.SessionRouter.Attach, when LeaseStore.Acquire reports
// a previous holder different from the connection that just acquired). The
// undo/redo stacks are session-wide, not scoped to any one connection, so
// without this a session B that takes over the write lease from session A
// could Undo an edit A made that B never asked to reverse -- not a
// corruption of the file (every entry is a real, valid inverse), but a real
// surprise: "undo" no longer means what the person pressing it intended.
// Clearing on handoff is the simpler of the two fixes this review
// considered (the other being per-connection-scoped stacks), matching this
// project's existing single-writer-at-a-time model: whoever currently holds
// the write lease owns the *entire* undo/redo history going forward, same
// as they own the entire document.
func (s *Session) ClearUndoHistory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearUndoHistoryLocked()
}

// clearUndoHistoryLocked is ClearUndoHistory's body, factored out so
// Compact (compact.go) -- which already holds s.mu for its whole call --
// can share it without a second, reentrant lock attempt on the
// non-reentrant s.mu.
func (s *Session) clearUndoHistoryLocked() {
	s.undoStack = nil
	s.redoStack = nil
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
	s.recordFieldOverlayLocked(footprint, redoCmd)
	s.DocVersion++

	action = entry.cmd.ActionName()
	params, err = resultParams(action, footprint)
	if err != nil {
		return undoEntry{}, "", "", nil, err
	}
	return undoEntry{targetUUID: entry.targetUUID, cmd: redoCmd}, action, entry.targetUUID, params, nil
}

// RollbackKind selects which of Session's three mutation shapes just ran,
// since RollbackLastMutation needs to know which stack received the push it
// must undo and how to restore the other stack.
type RollbackKind int

const (
	// RollbackForward undoes the effect of Apply, CreateSegment, CreateVia,
	// CreateFootprint, CreateZone, CreateGraphic, CreateText, DeleteObject,
	// or EditObject -- every mutation that pushes onto undoStack and clears
	// redoStack.
	RollbackForward RollbackKind = iota
	// RollbackUndo undoes the effect of Undo, which pushes onto redoStack.
	RollbackUndo
	// RollbackRedo undoes the effect of Redo, which pushes onto undoStack.
	RollbackRedo
)

// RollbackLastMutation undoes the single most recent mutation as if the
// request that caused it had never been made: unlike a real Undo/Redo, it
// leaves neither stack holding a trace the mutation could be resurrected
// from, and it restores DocVersion to its value before that mutation
// rather than advancing it further.
//
// Callers use this when a mutation applied successfully in-memory but a
// subsequent required step (ws.applyLocked's command-log append) failed,
// so the whole thing must look like it never happened -- the fixed
// mutation order (docs/architecture/session-and-protocol.md's "Mutation
// order is fixed, and the order matters": validate -> capture inverse -> patch ->
// doc_version++ -> append to session_commands -> ACK) exists precisely so
// this path is rare, but a transient log-append failure must not leave
// the client's NACK'd "nothing happened" belief silently false.
//
// Precondition: called immediately after the corresponding mutating call
// returned success, with nothing else having touched the session in
// between. This holds for every caller today: ws.SessionRouter holds its
// own lock for a whole request, and there is exactly one SessionRouter per
// Session, so no concurrent mutation can have touched either stack in the
// meantime.
//
// One disclosed, narrow gap: rolling back a RollbackForward mutation
// cannot recover a pre-existing redoStack the forward mutation itself
// discarded (standard undo/redo semantics: any new forward mutation always
// clears redo history, whether or not it's later rolled back) -- the
// client loses that redo capability same as if the mutation had simply
// succeeded, which is a cosmetic regression, not a data-integrity one.
func (s *Session) RollbackLastMutation(kind RollbackKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch kind {
	case RollbackForward:
		if len(s.undoStack) == 0 {
			return fmt.Errorf("session: no mutation to roll back")
		}
		entry := s.undoStack[len(s.undoStack)-1]
		if _, _, _, _, err := s.applyEntryLocked(entry); err != nil {
			return err
		}
		s.undoStack = s.undoStack[:len(s.undoStack)-1]
		s.DocVersion -= 2 // cancel both the forward mutation's ++ and this reversal's own ++
		return nil

	case RollbackUndo:
		if len(s.redoStack) == 0 {
			return fmt.Errorf("session: no undo to roll back")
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
			return fmt.Errorf("session: no redo to roll back")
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
		return fmt.Errorf("session: unknown rollback kind %d", kind)
	}
}

// resultParams reads a footprint's CURRENT state into the same parameter
// shape a client-initiated command of that action would have sent -- e.g.
// ActionMoveComponent reports the footprint's current x/y, exactly what
// MoveComponentParams carries (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol"). Must be called with s.mu already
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
	case ActionSetLocked:
		return setLockedResultParams(footprint)
	default: // ActionFlipComponent carries no parameters
		return json.RawMessage("{}"), nil
	}
}
