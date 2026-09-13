package session

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// compactionTestBoard is medium.kicad_pcb, not large.kicad_pcb: these are
// correctness tests run on every `go test ./...` invocation, and running
// thousands of create/delete cycles against the ~5.9M-node large board
// would make the default test run slow for no extra coverage -- the same
// size split arena_test.go's TestCorpusMemoryFootprint and
// internal/overlay/rematerialize_bench_test.go's TestArenaGrowthVsRematerialize
// already use. See BenchmarkCompactOnLargeBoard (compact_bench_test.go) for
// the large-board numbers, run explicitly via -bench.
const compactionTestBoard = "../../testdata/boards/medium.kicad_pcb"

func loadCompactionTestSession(t *testing.T) (*Session, []byte) {
	t.Helper()
	raw, err := os.ReadFile(compactionTestBoard)
	if err != nil {
		t.Skipf("corpus board not available: %v", err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return New("compact-test", "compact-test", doc), raw
}

// TestCompactReclaimsDeadNodes is ISS-06's core claim, proven rather than
// assumed: internal/kicad/arena.go's RemoveChild only unlinks sibling
// pointers ("Only the links change", its own doc comment) -- the deleted
// node's record stays resident in d.nodes forever until something rebuilds
// the arena from scratch. This does exactly that (many CREATE_VIA +
// DELETE_OBJECT cycles, then Compact) and checks the real, measured
// Document.NumNodes() before and after, not just that Compact runs without
// error.
func TestCompactReclaimsDeadNodes(t *testing.T) {
	s, _ := loadCompactionTestSession(t)
	startNodes := s.Doc.NumNodes()

	const cycles = 2000
	for i := 0; i < cycles; i++ {
		id := NewUUID()
		if err := s.CreateVia(id, CreateViaParams{
			X: 1, Y: 2, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
		}); err != nil {
			t.Fatalf("CreateVia cycle %d: %v", i, err)
		}
		if err := s.DeleteObject(id); err != nil {
			t.Fatalf("DeleteObject cycle %d: %v", i, err)
		}
	}
	beforeCompact := s.Doc.NumNodes()
	if beforeCompact <= startNodes {
		t.Fatalf("expected the arena to have grown from dead records after %d create+delete cycles (no free list, arena.go), got %d nodes vs %d at start", cycles, beforeCompact, startNodes)
	}

	if err := s.Compact(context.Background()); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	afterCompact := s.Doc.NumNodes()

	t.Logf("medium.kicad_pcb, %d create+delete cycles: start=%d nodes, before compact=%d nodes (+%d dead), after compact=%d nodes (reclaimed %d)",
		cycles, startNodes, beforeCompact, beforeCompact-startNodes, afterCompact, beforeCompact-afterCompact)

	if afterCompact >= beforeCompact {
		t.Fatalf("Compact did not reduce NumNodes(): before=%d after=%d", beforeCompact, afterCompact)
	}
	// Every created via was also deleted, so the live tree is content-
	// identical to the original -- Compact should reclaim ALL of the dead
	// growth, not just some of it, landing back exactly at the starting
	// node count (this also matches
	// internal/overlay/rematerialize_bench_test.go's
	// TestArenaGrowthVsRematerialize, which established the same net-zero
	// property for the re-materialize approach Compact reuses).
	if afterCompact != startNodes {
		t.Errorf("expected Compact to reclaim all dead growth back to the starting node count: start=%d after=%d", startNodes, afterCompact)
	}
}

// TestCompactIsByteExact is T-1's discipline applied to compaction: a
// compaction pass must never change what the document actually says, only
// how it's represented in memory. Proven with a real round-trip assertion
// (serialize before vs. after Compact, and a fresh reparse of the result),
// not assumed from Compact calling the same Parse/Serialize functions T-1
// already covers elsewhere.
func TestCompactIsByteExact(t *testing.T) {
	s, _ := loadCompactionTestSession(t)

	// Mix live creates and a delete so the document differs from the
	// original upload in both directions before compaction runs -- a pure
	// no-op document wouldn't exercise anything Compact actually does.
	keepID := NewUUID()
	if err := s.CreateVia(keepID, CreateViaParams{
		X: 12.5, Y: 34.75, Size: 0.8, Drill: 0.4, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
	}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}
	deleteID := NewUUID()
	if err := s.CreateVia(deleteID, CreateViaParams{
		X: 99, Y: 99, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
	}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}
	if err := s.DeleteObject(deleteID); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	before := kicad.Serialize(s.Doc)

	if err := s.Compact(context.Background()); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	after := kicad.Serialize(s.Doc)

	if before != after {
		t.Fatalf("Compact changed serialized content:\nbefore (%d bytes)\nafter  (%d bytes)", len(before), len(after))
	}

	// And the compacted document's own bytes must still round-trip on a
	// fresh parse, same as any other document (T-1).
	reparsed, err := kicad.ParseAsPCB(context.Background(), after)
	if err != nil {
		t.Fatalf("re-parsing the compacted document: %v", err)
	}
	if got := kicad.Serialize(reparsed); got != after {
		t.Fatalf("compacted document is not byte-exact on its own round trip")
	}

	// The kept via must still be findable post-compaction under its
	// original identity -- Compact rebuilds s.Index from the fresh
	// document, this confirms it actually indexed the right node.
	if _, ok := s.Index[keepID]; !ok {
		t.Fatalf("kept via %s missing from s.Index after Compact", keepID)
	}
	if _, ok := s.Index[deleteID]; ok {
		t.Fatalf("deleted via %s still present in s.Index after Compact", deleteID)
	}
}

// TestCompactClearsUndoHistory pins the disclosed UX tradeoff (Compact's
// own doc comment): both stacks hold Node cursors into the document
// Compact just replaced wholesale, so they must not survive it.
func TestCompactClearsUndoHistory(t *testing.T) {
	s, _ := loadCompactionTestSession(t)

	var targetUUID string
	for u, fp := range s.Index {
		if fp.Head() == "footprint" && !kicad.FootprintLocked(fp) {
			targetUUID = u
			break
		}
	}
	if targetUUID == "" {
		t.Skip("board has no unlocked footprint to move")
	}
	if err := s.Apply(targetUUID, MoveCommand{X: 10, Y: 20}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Sanity: undo is available before compaction.
	if len(s.undoStack) == 0 {
		t.Fatal("expected a pushed undo entry before Compact")
	}

	if err := s.Compact(context.Background()); err != nil {
		t.Fatalf("Compact: %v", err)
	}

	if len(s.undoStack) != 0 || len(s.redoStack) != 0 {
		t.Fatalf("expected Compact to clear undo/redo history: undoStack=%d redoStack=%d", len(s.undoStack), len(s.redoStack))
	}
	if _, _, _, err := s.Undo(); !errors.Is(err, ErrNothingToUndo) {
		t.Fatalf("Undo after Compact = %v, want ErrNothingToUndo", err)
	}
}
