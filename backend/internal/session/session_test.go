package session

import (
	"context"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func newTestSession(t *testing.T, src string) *Session {
	t.Helper()
	doc, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return New("sess-1", "proj-1", doc)
}

const testUUID = "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001"

func testBoard() string {
	// (net 0 "") matches every real board's own root declaration table
	// (even NewBlankBoard's, see backend/internal/kicad/testdata/
	// blank_board.kicad_pcb) -- without it this fixture looked
	// net-table-less to kicad.BuildNetTable, the same shape as a real v10
	// board, which made CreateSegment/CreateVia tests against a non-zero
	// Net synthesize (and fail to resolve) a net name instead of trusting
	// the numeric code the way a real pre-v10 board always does.
	return `(kicad_pcb (net 0 "") (footprint "R1" (uuid "` + testUUID + `") (at 10 20 90)))`
}

func TestApplyMoveThenUndo(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.Apply(testUUID, MoveCommand{X: 15, Y: 25}); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	x, y, _, err := kicad.AtPosition(s.Index[testUUID])
	if err != nil {
		t.Fatal(err)
	}
	if x != 15 || y != 25 {
		t.Errorf("after move: x,y = %v,%v, want 15,25", x, y)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 2 {
		t.Errorf("DocVersion = %d, want 2 (undo also advances version)", s.DocVersion)
	}
	x, y, _, err = kicad.AtPosition(s.Index[testUUID])
	if err != nil {
		t.Fatal(err)
	}
	if x != 10 || y != 20 {
		t.Errorf("after undo: x,y = %v,%v, want 10,20", x, y)
	}
}

func TestUndoThenRedo(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.Apply(testUUID, RotateCommand{Angle: 180}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	_, _, angle, err := kicad.AtPosition(s.Index[testUUID])
	if err != nil {
		t.Fatal(err)
	}
	if angle != 90 {
		t.Errorf("after undo: angle = %v, want 90 (original)", angle)
	}

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	_, _, angle, err = kicad.AtPosition(s.Index[testUUID])
	if err != nil {
		t.Fatal(err)
	}
	if angle != 180 {
		t.Errorf("after redo: angle = %v, want 180", angle)
	}
}

func TestApplyClearsRedoStack(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.Apply(testUUID, MoveCommand{X: 1, Y: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(testUUID, MoveCommand{X: 2, Y: 2}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Redo(); err != ErrNothingToRedo {
		t.Errorf("Redo() err = %v, want ErrNothingToRedo (a new Apply must clear redo)", err)
	}
}

func TestApplyUnknownTarget(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.Apply("does-not-exist", MoveCommand{X: 1, Y: 1}); err != ErrUnknownTarget {
		t.Errorf("Apply() err = %v, want ErrUnknownTarget", err)
	}
}

// TestApplyLockedFootprintRejected covers both real (locked) representations
// (kicad.FootprintLocked's doc comment): the KiCad 9 (locked yes) child list
// and the older bare "locked" header atom. Neither MOVE, ROTATE, nor FLIP
// may touch a locked footprint, and doc_version must not advance.
func TestApplyLockedFootprintRejected(t *testing.T) {
	boards := map[string]string{
		"list form (locked yes)": `(kicad_pcb (footprint "MountingHole" (locked yes) (layer "F.Cu")
			(uuid "` + testUUID + `") (at 10 20 90)))`,
		"bare atom form": `(kicad_pcb (footprint "otter:LFCSP" locked (layer "F.Cu")
			(uuid "` + testUUID + `") (at 10 20 90)))`,
	}

	for name, board := range boards {
		t.Run(name, func(t *testing.T) {
			s := newTestSession(t, board)

			if err := s.Apply(testUUID, MoveCommand{X: 15, Y: 25}); err != ErrLocked {
				t.Errorf("Apply(Move) err = %v, want ErrLocked", err)
			}
			if err := s.Apply(testUUID, RotateCommand{Angle: 180}); err != ErrLocked {
				t.Errorf("Apply(Rotate) err = %v, want ErrLocked", err)
			}
			if err := s.Apply(testUUID, FlipCommand{}); err != ErrLocked {
				t.Errorf("Apply(Flip) err = %v, want ErrLocked", err)
			}
			if s.DocVersion != 0 {
				t.Errorf("DocVersion = %d, want 0 (no rejected command may advance it)", s.DocVersion)
			}

			x, y, angle, err := kicad.AtPosition(s.Index[testUUID])
			if err != nil {
				t.Fatal(err)
			}
			if x != 10 || y != 20 || angle != 90 {
				t.Errorf("position = (%v, %v, %v), want unchanged (10, 20, 90)", x, y, angle)
			}
		})
	}
}

func TestUndoWithEmptyStack(t *testing.T) {
	s := newTestSession(t, testBoard())
	if _, _, _, err := s.Undo(); err != ErrNothingToUndo {
		t.Errorf("Undo() err = %v, want ErrNothingToUndo", err)
	}
}

func TestUndoRedoRoundTripRestoresExactRawText(t *testing.T) {
	// The (at ...) originally has no third argument; rotate appends one,
	// undo must remove it again rather than leaving a "0" behind.
	s := newTestSession(t, `(kicad_pcb (footprint "R1" (uuid "`+testUUID+`") (at 10 20)))`)

	if err := s.Apply(testUUID, RotateCommand{Angle: 45}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}

	at := s.Index[testUUID].Child("at")
	if at.NumChildren() != 3 { // head + x + y, angle argument removed again
		t.Errorf("at.NumChildren() = %d, want 3 after undo", at.NumChildren())
	}

	got := kicad.Serialize(s.Doc)
	want := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`
	if got != want {
		t.Errorf("Serialize after undo = %q, want %q", got, want)
	}
}

func flipTestBoardSrc() string {
	return `(kicad_pcb (footprint "R1" (layer "F.Cu") (uuid "` + testUUID + `") (at 10 20 90)))`
}

func TestApplyFlipThenUndoThenRedo(t *testing.T) {
	s := newTestSession(t, flipTestBoardSrc())

	if err := s.Apply(testUUID, FlipCommand{}); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	fp := s.Index[testUUID]
	if l := fp.Child("layer"); kicad.AtomValue(l.ChildAt(1)) != "B.Cu" {
		t.Errorf("layer = %q, want B.Cu", kicad.AtomValue(l.ChildAt(1)))
	}
	if _, _, angle, err := kicad.AtPosition(fp); err != nil || angle != 90 { // 180 - 90
		t.Errorf("angle = %v (err %v), want 90", angle, err)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 2 {
		t.Errorf("DocVersion = %d, want 2 (undo also advances version)", s.DocVersion)
	}
	got := kicad.Serialize(s.Doc)
	want := flipTestBoardSrc()
	if got != want {
		t.Errorf("Serialize after undo = %q, want %q (byte-exact)", got, want)
	}

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if l := fp.Child("layer"); kicad.AtomValue(l.ChildAt(1)) != "B.Cu" {
		t.Errorf("after redo: layer = %q, want B.Cu", kicad.AtomValue(l.ChildAt(1)))
	}
}

// TestClearUndoHistoryDiscardsBothStacks is ISS-07's unit-level guard on
// Session.ClearUndoHistory itself, underneath the WS-level regression test
// (ws.TestUndoHistoryClearsOnWriteLeaseHandoff) that exercises this through
// a real write-lease handoff: after clearing, both Undo and Redo must
// behave exactly as they would on a session that never had any history at
// all (ErrNothingToUndo/ErrNothingToRedo), not silently succeed against
// whatever was pushed before the clear.
func TestClearUndoHistoryDiscardsBothStacks(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.Apply(testUUID, MoveCommand{X: 15, Y: 25}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	// Sanity check: there is now one redo entry available (the just-undone
	// move), proving this test actually exercises non-empty stacks.
	if _, _, _, err := s.Redo(); err != nil {
		t.Fatalf("Redo before ClearUndoHistory: %v (want it to succeed, proving the redo stack was non-empty)", err)
	}

	// Re-populate both stacks (undo the redo above), then clear.
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	s.ClearUndoHistory()

	if _, _, _, err := s.Undo(); err != ErrNothingToUndo {
		t.Errorf("Undo() after ClearUndoHistory err = %v, want ErrNothingToUndo", err)
	}
	if _, _, _, err := s.Redo(); err != ErrNothingToRedo {
		t.Errorf("Redo() after ClearUndoHistory err = %v, want ErrNothingToRedo", err)
	}
}
