package session

import (
	"context"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Compact rebuilds s.Doc, s.Index, and s.NetTable from scratch out of the
// session's OWN current serialized state -- not from history, unlike
// Reconstruct (reconstruct.go), which replays the command log against the
// original upload. It runs the exact same three calls session.New already
// makes when a session is first created (kicad.Parse, kicad.BuildFullIndex,
// kicad.BuildNetTable), just re-run against kicad.Serialize(s.Doc) instead
// of the original source bytes.
//
// # Why this reclaims memory
//
// internal/kicad/arena.go's arena is append-only, and RemoveChild's own doc
// comment says it plainly: "Only the links change" -- a deleted node's
// record stays in d.nodes forever, unreachable from the root but still
// resident, and intern() has no dedup beyond the small recent-window cache
// added alongside this method (arena.go's internLRU). A long-lived,
// heavily-edited session's arena therefore grows with edit COUNT, not
// distinct content. kicad.Serialize walks the tree from the root exactly as
// it stands right now, so every dead record -- and every pool entry only a
// dead record pointed to -- is simply never emitted; re-parsing that output
// builds a fresh arena containing only what is still live.
//
// # Why this is not run per-mutation
//
// This is exactly the "re-materialize" option benchmarked and explicitly
// disqualified as a per-mutation strategy: serialize+reparse costs 373ms
// and ~483MB on testdata/boards/large.kicad_pcb (~5.9M nodes), about
// 204,000x the cost of today's in-place append-only mutation (see
// backend/internal/overlay/rematerialize_bench_test.go and
// tmp/planning/track4_2_rematerialize_benchmark.md). Compact must be
// invoked periodically -- see internal/ws/router.go's node-growth trigger
// -- never from the per-mutation path.
//
// # UX tradeoff -- stated plainly, not buried
//
// Calling Compact clears the session's undo and redo history. Both stacks
// (undoStack/redoStack) hold Node cursors -- arena indices into s.Doc
// specifically -- and every one becomes meaningless, or worse silently
// aliases an unrelated node at the same index, once s.Doc is replaced
// wholesale by the freshly parsed document below, which has its own,
// independently numbered arena. A user who has been editing for a while
// and happens to cross the compaction threshold will see their undo
// history disappear with no action of their own -- a real, visible
// behavior change, not an implementation detail to gloss over.
//
// # Locking
//
// s.mu is held for the whole call, not just the final swap, matching every
// other Session method (Apply, CreateSegment, DeleteObject, ... --
// session.go, structural.go) which also holds it for their entire body.
// Splitting the lock around the expensive kicad.Parse call would open a
// window where a mutation applied by another path between this method's
// Serialize and its swap of s.Doc would be silently discarded by that
// swap -- lost, not just delayed. Compaction is rare by construction (see
// the trigger's own threshold), so paying serialize+parse's real cost
// inside the lock, rather than racing to shorten the critical section, is
// the safe choice here.
func (s *Session) Compact(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	serialized := kicad.Serialize(s.Doc)
	doc, err := kicad.Parse(ctx, serialized)
	if err != nil {
		return fmt.Errorf("session: compact: reparsing serialized document: %w", err)
	}

	s.Doc = doc
	s.Index = kicad.BuildFullIndex(doc.Root())
	s.NetTable = kicad.BuildNetTable(doc.Root())
	// See this method's own doc comment ("UX tradeoff") for why this is not
	// optional: both stacks hold cursors into the document just replaced
	// above. clearUndoHistoryLocked (not the exported ClearUndoHistory,
	// which takes s.mu itself) since s.mu is already held here.
	s.clearUndoHistoryLocked()
	// R-AI-3 dual-write (docs/plan/phase_06.md): Compact already does a
	// full-state reset for the arena-growth reason above -- reusing that
	// same moment to rebase the overlay bookkeeping means there is exactly
	// one rebase implementation in the package (overlay_hooks.go's
	// rebaseOverlayLocked), not a second one duplicated here.
	s.rebaseOverlayLocked()
	return nil
}
