package session

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// Fork returns an independent Session over a verbatim copy of the current document: same node ids (derived
// ids are carried, not re-derived), same doc_version, empty undo history. Mutating the fork never touches s.
// It is how the assistant authors a proposal without a privileged write path: ops replay on the fork through
// the ordinary session commands, and only a later merge replays them on the live session.
//
// Cost is O(document) (arena copy), not O(1); the overlay-over-shared-Base design in docs/architecture.md
// would make it O(1) but needs an overlay authoring layer that does not exist yet.
func (s *Session) Fork() *Session {
	s.mu.Lock()
	defer s.mu.Unlock()

	scratch := kicad.NewDocument()
	root := scratch.CopyFrom(s.Doc.Root())
	scratch.SetTrailingBytes(s.Doc.Trailing())
	if err := scratch.SetRoot(root); err != nil {
		panic("session: fork: " + err.Error()) // root was just created in scratch; unreachable
	}

	f := &Session{
		ID:         s.ID + "/fork",
		ProjectID:  s.ProjectID,
		Doc:        scratch,
		Index:      s.carryIdentitiesLocked(root),
		NetTable:   kicad.BuildNetTable(root),
		DocVersion: s.DocVersion,
		acc:        newOverlayAccumulator(),
	}
	f.baseSnap = newBaseSnapshot(scratch)
	return f
}

// CurrentDocVersion returns the doc_version under the read lock.
func (s *Session) CurrentDocVersion() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DocVersion
}
