package schsession

import (
	"context"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func newTestSession(t *testing.T, src string) *Session {
	t.Helper()
	doc, err := kicad.ParseAs(context.Background(), src, kicad.RootKiCadSch)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return New("sess-1", "proj-1", doc)
}

// newRealCorpusSession loads a real schematic from this project's own
// corpus rather than a synthetic fixture -- used for tests where a fully
// realistic document (real lib_symbols cache, real symbol instances to
// annotate against) matters more than a minimal fixture.
func newRealCorpusSession(t *testing.T, filename string) *Session {
	t.Helper()
	src, err := os.ReadFile("../../testdata/schematics/" + filename)
	if err != nil {
		t.Fatalf("reading %s: %v", filename, err)
	}
	return newTestSession(t, string(src))
}

const testSymbolUUID = "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001"

func testSchematic() string {
	return `(kicad_sch (version 20221206) (generator eeschema) (uuid "00000000-0000-0000-0000-000000000001")
  (symbol (lib_id "Device:R") (at 10 20 0) (unit 1) (uuid "` + testSymbolUUID + `")
    (property "Reference" "R1" (at 12 18 0) (effects (font (size 1.27 1.27))))
    (property "Value" "10k" (at 12 22 0) (effects (font (size 1.27 1.27))))
  ))`
}

func TestApplyMoveThenUndo(t *testing.T) {
	s := newTestSession(t, testSchematic())

	if err := s.Apply(testSymbolUUID, MoveCommand{X: 15, Y: 25}); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	x, y, _, err := kicad.AtPosition(s.Index[testSymbolUUID])
	if err != nil {
		t.Fatal(err)
	}
	if x != 15 || y != 25 {
		t.Errorf("position after move = (%v, %v), want (15, 25)", x, y)
	}

	targetUUID, action, params, err := s.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if targetUUID != testSymbolUUID {
		t.Errorf("Undo targetUUID = %q, want %q", targetUUID, testSymbolUUID)
	}
	if action != ActionMoveSymbol {
		t.Errorf("Undo action = %q, want %q", action, ActionMoveSymbol)
	}
	if string(params) != `{"x":10,"y":20}` {
		t.Errorf("Undo params = %s, want original position", params)
	}
}

func TestApplyRejectsNonSymbolTarget(t *testing.T) {
	src := testSchematic()
	s := newTestSession(t, src)
	id := kicad.NewUUID()
	if err := s.CreateWire(id, CreateWireParams{StartX: 0, StartY: 0, EndX: 1, EndY: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(id, MoveCommand{X: 5, Y: 5}); err != ErrUnknownTarget {
		t.Fatalf("Apply(wire) error = %v, want ErrUnknownTarget", err)
	}
}

func TestMirrorSymbolThenUndo(t *testing.T) {
	s := newTestSession(t, testSchematic())
	if err := s.Apply(testSymbolUUID, MirrorCommand{Axis: "y"}); err != nil {
		t.Fatal(err)
	}
	m := s.Index[testSymbolUUID].Child("mirror")
	if m.IsNil() || kicad.AtomValue(m.ChildAt(1)) != "y" {
		t.Fatal("mirror not applied")
	}

	targetUUID, action, params, err := s.Undo()
	if err != nil {
		t.Fatal(err)
	}
	if targetUUID != testSymbolUUID || action != ActionMirrorSymbol {
		t.Fatalf("Undo target/action = %s/%s, want %s/%s", targetUUID, action, testSymbolUUID, ActionMirrorSymbol)
	}
	if string(params) != `{"axis":""}` {
		t.Errorf("Undo params = %s, want axis cleared", params)
	}
	if !s.Index[testSymbolUUID].Child("mirror").IsNil() {
		t.Fatal("mirror still present after undo")
	}
}

func TestEditObjectReferenceThenUndo(t *testing.T) {
	s := newTestSession(t, testSchematic())
	newRef := "R2"
	if err := s.EditObject(testSymbolUUID, EditObjectParams{Reference: &newRef}); err != nil {
		t.Fatal(err)
	}
	if got := readProperty(s.Index[testSymbolUUID], "Reference"); got != "R2" {
		t.Fatalf("Reference = %q, want R2", got)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := readProperty(s.Index[testSymbolUUID], "Reference"); got != "R1" {
		t.Fatalf("Reference after undo = %q, want R1", got)
	}
}
