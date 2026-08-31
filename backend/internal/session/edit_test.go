package session

import (
	"encoding/json"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func float64Ptr(f float64) *float64 { return &f }

func TestEditObjectSegmentWidth(t *testing.T) {
	src := `(kicad_pcb (segment (start 1 2) (end 3 4) (width 0.25) (layer "F.Cu") (net 1) (uuid "11111111-1111-1111-1111-111111111111")))`
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	const segID = "11111111-1111-1111-1111-111111111111"
	if err := s.EditObject(segID, EditObjectParams{Width: float64Ptr(0.5)}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	_, _, _, _, width, _, _, err := kicad.SegmentFields(s.Index[segID], nil)
	if err != nil {
		t.Fatal(err)
	}
	if width != 0.5 {
		t.Errorf("width after edit = %v, want 0.5", width)
	}

	targetUUID, action, params, err := s.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if targetUUID != segID || action != ActionEditObject {
		t.Errorf("Undo = %q,%q, want %q,%q", targetUUID, action, segID, ActionEditObject)
	}
	var p EditObjectParams
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	if p.Width == nil || *p.Width != 0.25 {
		t.Errorf("Undo reported width = %v, want 0.25 (restored)", p.Width)
	}

	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("edit-then-undo did not round-trip to the original bytes")
	}
}

func TestEditObjectViaSizeAndDrill(t *testing.T) {
	src := `(kicad_pcb (via (at 5 6) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 1) (uuid "22222222-2222-2222-2222-222222222222")))`
	s := newTestSession(t, src)
	const viaID = "22222222-2222-2222-2222-222222222222"

	if err := s.EditObject(viaID, EditObjectParams{Size: float64Ptr(0.8), Drill: float64Ptr(0.4)}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}
	_, _, size, drill, _, _, _, err := kicad.ViaFields(s.Index[viaID], nil)
	if err != nil {
		t.Fatal(err)
	}
	if size != 0.8 || drill != 0.4 {
		t.Errorf("size,drill after edit = %v,%v, want 0.8,0.4", size, drill)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	_, _, size, drill, _, _, _, err = kicad.ViaFields(s.Index[viaID], nil)
	if err != nil {
		t.Fatal(err)
	}
	if size != 0.6 || drill != 0.3 {
		t.Errorf("size,drill after undo = %v,%v, want 0.6,0.3 (restored)", size, drill)
	}
}

func TestEditObjectRejectsWrongFieldForNodeKind(t *testing.T) {
	src := `(kicad_pcb (segment (start 1 2) (end 3 4) (width 0.25) (layer "F.Cu") (net 1) (uuid "11111111-1111-1111-1111-111111111111")))`
	s := newTestSession(t, src)
	// Size/drill don't apply to a segment.
	if err := s.EditObject("11111111-1111-1111-1111-111111111111", EditObjectParams{Size: float64Ptr(1)}); err == nil {
		t.Error("EditObject(segment, size) succeeded, want an error")
	}
}

func TestEditObjectUnknownTarget(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.EditObject("00000000-0000-0000-0000-000000000000", EditObjectParams{Width: float64Ptr(1)}); err != ErrUnknownTarget {
		t.Errorf("EditObject(unknown) = %v, want ErrUnknownTarget", err)
	}
}
