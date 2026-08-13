package session

import (
	"encoding/json"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestCreateSegmentAssignsIdentityAndIndexesIt(t *testing.T) {
	s := newTestSession(t, testBoard())

	id := kicad.NewUUID()
	if err := s.CreateSegment(id, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("created segment is not indexed by its identity")
	}
	if node.Head() != "segment" {
		t.Errorf("indexed node Head() = %q, want segment", node.Head())
	}
}

func TestCreateSegmentThenUndoRemovesItAndRoundTrips(t *testing.T) {
	src := testBoard()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateSegment(id, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}

	targetUUID, action, params, err := s.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if targetUUID != id {
		t.Errorf("Undo targetUUID = %q, want %q", targetUUID, id)
	}
	if action != ActionDeleteObject {
		t.Errorf("Undo action = %q, want %q", action, ActionDeleteObject)
	}
	if string(params) != "{}" {
		t.Errorf("Undo params = %s, want {}", params)
	}
	if _, ok := s.Index[id]; ok {
		t.Error("segment still indexed after undo of its creation")
	}
	if s.DocVersion != 2 {
		t.Errorf("DocVersion = %d, want 2 (create + undo)", s.DocVersion)
	}

	if got := kicad.Serialize(s.Doc); got != original {
		t.Errorf("create-then-undo did not round-trip to the original board")
	}
}

func TestCreateSegmentUndoThenRedoRestoresIt(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateSegment(id, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	afterCreate := kicad.Serialize(s.Doc)

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	targetUUID, action, params, err := s.Redo()
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if targetUUID != id {
		t.Errorf("Redo targetUUID = %q, want %q", targetUUID, id)
	}
	if action != ActionCreateTrace {
		t.Errorf("Redo action = %q, want %q", action, ActionCreateTrace)
	}
	var p CreateSegmentParams
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatalf("unmarshaling redo params: %v", err)
	}
	if p.StartX != 1 || p.StartY != 2 || p.EndX != 3 || p.EndY != 4 || p.Width != 0.25 || p.Layer != "F.Cu" || p.Net != 1 {
		t.Errorf("Redo params = %+v, want the original create's fields", p)
	}

	if _, ok := s.Index[id]; !ok {
		t.Error("segment not indexed after redo")
	}
	if got := kicad.Serialize(s.Doc); got != afterCreate {
		t.Error("redo did not reproduce the exact post-create state")
	}
}

func TestDeleteObjectThenUndoRestoresExactBytes(t *testing.T) {
	src := `(kicad_pcb
	(footprint "R1" (uuid "` + testUUID + `") (at 10 20 90))
	(segment (start 1 2) (end 3 4) (width 0.25) (layer "F.Cu") (net 1) (uuid "11111111-1111-1111-1111-111111111111"))
)`
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	const segID = "11111111-1111-1111-1111-111111111111"
	if err := s.DeleteObject(segID); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if _, ok := s.Index[segID]; ok {
		t.Error("segment still indexed after DeleteObject")
	}
	if got := kicad.Serialize(s.Doc); got == original {
		t.Fatal("Serialize after DeleteObject is identical to the original -- nothing was removed")
	}

	targetUUID, action, _, err := s.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if targetUUID != segID {
		t.Errorf("Undo targetUUID = %q, want %q", targetUUID, segID)
	}
	if action != ActionCreateTrace {
		t.Errorf("Undo action = %q, want %q (undoing a delete looks like a create)", action, ActionCreateTrace)
	}
	if _, ok := s.Index[segID]; !ok {
		t.Error("segment not re-indexed after undoing its deletion")
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("delete-then-undo did not round-trip to the original bytes")
	}
}

func TestDeleteObjectUnknownTarget(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.DeleteObject("00000000-0000-0000-0000-000000000000"); err != ErrUnknownTarget {
		t.Errorf("DeleteObject(unknown) = %v, want ErrUnknownTarget", err)
	}
}

func TestDeleteObjectRejectsLockedFootprint(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (locked yes) (uuid "` + testUUID + `") (at 10 20)))`
	s := newTestSession(t, src)
	if err := s.DeleteObject(testUUID); err != ErrLocked {
		t.Errorf("DeleteObject(locked footprint) = %v, want ErrLocked", err)
	}
}

func TestCreateViaAndDeleteRoundTrip(t *testing.T) {
	s := newTestSession(t, testBoard())
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateVia(id, CreateViaParams{X: 5, Y: 6, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}
	if _, ok := s.Index[id]; !ok {
		t.Fatal("via not indexed after CreateVia")
	}

	if err := s.DeleteObject(id); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("create-via-then-delete did not round-trip to the original board")
	}
}

// TestMoveComponentRejectsViaTarget confirms Apply's footprint-type guard
// (architecture Δ1): a via has its own (at ...) node too, so without this
// check MOVE_COMPONENT against a via's UUID would silently succeed at the
// wrong semantic.
func TestMoveComponentRejectsViaTarget(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateVia(id, CreateViaParams{X: 5, Y: 6, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}
	if err := s.Apply(id, MoveCommand{X: 99, Y: 99}); err != ErrUnknownTarget {
		t.Errorf("Apply(MoveCommand) against a via = %v, want ErrUnknownTarget", err)
	}
}
