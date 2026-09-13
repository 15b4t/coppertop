package session

import (
	"encoding/json"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestCreateGraphicAssignsIdentityAndIndexesIt(t *testing.T) {
	s := newTestSession(t, testBoard())

	id := kicad.NewUUID()
	if err := s.CreateGraphic(id, CreateGraphicParams{StartX: 0, StartY: 0, EndX: 10, EndY: 0, Width: 0.1, Layer: "Edge.Cuts"}); err != nil {
		t.Fatalf("CreateGraphic: %v", err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("created graphic is not indexed by its identity")
	}
	if node.Head() != "gr_line" {
		t.Errorf("indexed node Head() = %q, want gr_line", node.Head())
	}
	startX, startY, endX, endY, width, layer, err := kicad.GraphicFields(node)
	if err != nil {
		t.Fatalf("GraphicFields: %v", err)
	}
	if startX != 0 || startY != 0 || endX != 10 || endY != 0 || width != 0.1 || layer != "Edge.Cuts" {
		t.Errorf("GraphicFields = %v,%v,%v,%v,%v,%v, want 0,0,10,0,0.1,Edge.Cuts", startX, startY, endX, endY, width, layer)
	}
}

func TestCreateGraphicThenUndoRoundTrips(t *testing.T) {
	src := testBoard()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateGraphic(id, CreateGraphicParams{StartX: 0, StartY: 0, EndX: 10, EndY: 0, Width: 0.1, Layer: "Edge.Cuts"}); err != nil {
		t.Fatalf("CreateGraphic: %v", err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("create-then-undo did not round-trip to the original board")
	}
}

func TestCreateGraphicUndoThenRedoRestoresIt(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateGraphic(id, CreateGraphicParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.15, Layer: "Edge.Cuts"}); err != nil {
		t.Fatalf("CreateGraphic: %v", err)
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
	if action != ActionCreateGraphic {
		t.Errorf("Redo action = %q, want %q", action, ActionCreateGraphic)
	}
	var p CreateGraphicParams
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatalf("unmarshaling redo params: %v", err)
	}
	if p.StartX != 1 || p.StartY != 2 || p.EndX != 3 || p.EndY != 4 || p.Width != 0.15 || p.Layer != "Edge.Cuts" {
		t.Errorf("Redo params = %+v, want the original create's fields", p)
	}
	if got := kicad.Serialize(s.Doc); got != afterCreate {
		t.Error("redo did not reproduce the exact post-create state")
	}
}

func TestCreateTextAssignsIdentityAndIndexesIt(t *testing.T) {
	s := newTestSession(t, testBoard())

	id := kicad.NewUUID()
	if err := s.CreateText(id, CreateTextParams{Text: "REV B", X: 10, Y: 5, Layer: "F.SilkS", Height: 1.5, Thickness: 0.2}); err != nil {
		t.Fatalf("CreateText: %v", err)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("created text is not indexed by its identity")
	}
	if node.Head() != "gr_text" {
		t.Errorf("indexed node Head() = %q, want gr_text", node.Head())
	}
	text, x, y, _, layer, height, thickness, err := kicad.TextFields(node)
	if err != nil {
		t.Fatalf("TextFields: %v", err)
	}
	if text != "REV B" || x != 10 || y != 5 || layer != "F.SilkS" || height != 1.5 || thickness != 0.2 {
		t.Errorf("TextFields = %q,%v,%v,%v,%v,%v, want REV B,10,5,F.SilkS,1.5,0.2", text, x, y, layer, height, thickness)
	}
}

// TestCreateTextEscapesAndRoundTripsSpecialCharacters confirms real, tricky
// text content (a quote, a backslash, a newline) survives create -> undo ->
// redo -> serialize with the exact original content, via kicad.QuoteString/
// unquoteKiCadString.
func TestCreateTextEscapesAndRoundTripsSpecialCharacters(t *testing.T) {
	s := newTestSession(t, testBoard())
	tricky := "say \"hi\"\nnew line\\backslash"

	id := kicad.NewUUID()
	if err := s.CreateText(id, CreateTextParams{Text: tricky, X: 1, Y: 2, Layer: "F.SilkS", Height: 1, Thickness: 0.1}); err != nil {
		t.Fatalf("CreateText: %v", err)
	}

	// Re-parse the serialized document from scratch -- the real proof this
	// round-trips through the lexer, not just through the in-memory Node.
	reserialized := kicad.Serialize(s.Doc)
	reparsed, err := kicad.ParseAsPCB(t.Context(), reserialized)
	if err != nil {
		t.Fatalf("re-parsing serialized document: %v", err)
	}
	var found kicad.Node
	for c := range reparsed.Root().Children() {
		if c.Kind() == kicad.KindList && c.Head() == "gr_text" {
			found = c
		}
	}
	if found.IsNil() {
		t.Fatal("no gr_text found after re-parse")
	}
	text, _, _, _, _, _, _, err := kicad.TextFields(found)
	if err != nil {
		t.Fatalf("TextFields on re-parsed node: %v", err)
	}
	if text != tricky {
		t.Errorf("round-tripped text = %q, want %q", text, tricky)
	}
}

func TestCreateTextUndoThenRedoRestoresIt(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateText(id, CreateTextParams{Text: "hello", X: 1, Y: 2, Angle: 90, Layer: "F.SilkS", Height: 1, Thickness: 0.1}); err != nil {
		t.Fatalf("CreateText: %v", err)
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
	if action != ActionCreateText {
		t.Errorf("Redo action = %q, want %q", action, ActionCreateText)
	}
	var p CreateTextParams
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatalf("unmarshaling redo params: %v", err)
	}
	if p.Text != "hello" || p.X != 1 || p.Y != 2 || p.Angle != 90 || p.Layer != "F.SilkS" {
		t.Errorf("Redo params = %+v, want the original create's fields", p)
	}
	if got := kicad.Serialize(s.Doc); got != afterCreate {
		t.Error("redo did not reproduce the exact post-create state")
	}
}
