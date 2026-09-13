package session

import (
	"encoding/json"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestEditObjectGrLineWidth(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateGraphic(id, CreateGraphicParams{StartX: 0, StartY: 0, EndX: 10, EndY: 0, Width: 0.1, Layer: "Edge.Cuts"}); err != nil {
		t.Fatalf("CreateGraphic: %v", err)
	}

	newWidth := 0.2
	if err := s.EditObject(id, EditObjectParams{Width: &newWidth}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}
	_, _, _, _, width, _, err := kicad.GraphicFields(s.Index[id])
	if err != nil {
		t.Fatal(err)
	}
	if width != 0.2 {
		t.Errorf("width = %v, want 0.2", width)
	}

	if _, _, params, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	} else {
		var p EditObjectParams
		if err := json.Unmarshal(params, &p); err != nil {
			t.Fatal(err)
		}
		if p.Width == nil || *p.Width != 0.1 {
			t.Errorf("undo restored width = %v, want 0.1", p.Width)
		}
	}
}

func TestEditObjectGrTextFields(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateText(id, CreateTextParams{Text: "REV A", X: 1, Y: 2, Layer: "F.SilkS", Height: 1, Thickness: 0.1}); err != nil {
		t.Fatalf("CreateText: %v", err)
	}

	newText := "REV B"
	newHeight := 1.5
	newThickness := 0.15
	if err := s.EditObject(id, EditObjectParams{Text: &newText, Height: &newHeight, Thickness: &newThickness}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}
	text, _, _, _, _, height, thickness, err := kicad.TextFields(s.Index[id])
	if err != nil {
		t.Fatal(err)
	}
	if text != "REV B" || height != 1.5 || thickness != 0.15 {
		t.Errorf("got text=%q height=%v thickness=%v, want REV B,1.5,0.15", text, height, thickness)
	}

	editedState := kicad.Serialize(s.Doc)
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	text, _, _, _, _, height, thickness, err = kicad.TextFields(s.Index[id])
	if err != nil {
		t.Fatal(err)
	}
	if text != "REV A" || height != 1 || thickness != 0.1 {
		t.Errorf("after undo: text=%q height=%v thickness=%v, want REV A,1,0.1", text, height, thickness)
	}

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if got := kicad.Serialize(s.Doc); got != editedState {
		t.Error("redo did not reproduce the exact post-edit state")
	}
}

func TestEditObjectZoneClearance(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())
	id := kicad.NewUUID()
	if _, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
	}); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}

	newClearance := 0.3
	if err := s.EditObject(id, EditObjectParams{Clearance: &newClearance}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}
	node := s.Index[id]
	connectNode := node.Child("connect_pads")
	clearanceNode := connectNode.Child("clearance")
	if clearanceNode.ChildAt(1).Raw() != "0.3" {
		t.Errorf("clearance raw = %q, want 0.3", clearanceNode.ChildAt(1).Raw())
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	clearanceNode = node.Child("connect_pads").Child("clearance")
	if clearanceNode.ChildAt(1).Raw() != "0.2" {
		t.Errorf("after undo, clearance raw = %q, want 0.2", clearanceNode.ChildAt(1).Raw())
	}
}

func TestEditObjectGrTextEscapesNewText(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateText(id, CreateTextParams{Text: "plain", X: 1, Y: 2, Layer: "F.SilkS", Height: 1, Thickness: 0.1}); err != nil {
		t.Fatalf("CreateText: %v", err)
	}
	tricky := `has "quotes" and \backslash`
	if err := s.EditObject(id, EditObjectParams{Text: &tricky}); err != nil {
		t.Fatalf("EditObject: %v", err)
	}

	reparsed, err := kicad.ParseAsPCB(t.Context(), kicad.Serialize(s.Doc))
	if err != nil {
		t.Fatalf("re-parsing: %v", err)
	}
	node, ok := kicad.BuildFullIndex(reparsed.Root())[id]
	if !ok {
		t.Fatal("text node not found after re-parse")
	}
	text, _, _, _, _, _, _, err := kicad.TextFields(node)
	if err != nil {
		t.Fatal(err)
	}
	if text != tricky {
		t.Errorf("round-tripped text = %q, want %q", text, tricky)
	}
}
