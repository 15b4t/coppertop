package schsession

import (
	"context"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func newTestSession(t *testing.T, src string) *Session {
	t.Helper()
	doc, err := kicad.ParseAsSchematic(context.Background(), src)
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
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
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

// TestEditObjectReference_KeepsInstancesPathInSync is a regression test for
// a real bug found via real Docker-backed kicad-cli verification (Phase 3
// slice 5): a symbol instance's own (instances (project ... (path ...
// (reference "...") ...)))) block carries a SECOND copy of the reference,
// alongside the top-level (property "Reference" ...) EditObject changes --
// leaving these two out of sync makes real kicad-cli's own schematic
// loader refuse the file outright ("Failed to load schematic", exit 3),
// even though this project's own byte-exact round-trip tests never catch
// it (they don't check cross-field consistency against a real loader).
// Uses a real corpus symbol (which, unlike this package's own minimal
// testSchematic fixture, has a real (instances ...) block to exercise).
func TestEditObjectReference_KeepsInstancesPathInSync(t *testing.T) {
	const realSymbolUUID = "00000000-0000-0000-0000-000056d71773" // J1, Arduino_Uno.kicad_sch
	s := newRealCorpusSession(t, "Arduino_Uno.kicad_sch")

	node, ok := s.Index[realSymbolUUID]
	if !ok {
		t.Fatalf("test assumption violated: symbol %s not found", realSymbolUUID)
	}
	instanceRefBefore := readInstanceReferenceForTest(t, node)
	if instanceRefBefore != "J1" {
		t.Fatalf("test assumption violated: instance reference = %q, want J1", instanceRefBefore)
	}

	newRef := "J99"
	if err := s.EditObject(realSymbolUUID, EditObjectParams{Reference: &newRef}); err != nil {
		t.Fatal(err)
	}
	if got := readProperty(node, "Reference"); got != "J99" {
		t.Fatalf("top-level Reference property = %q, want J99", got)
	}
	if got := readInstanceReferenceForTest(t, node); got != "J99" {
		t.Fatalf("instances/project/path/reference = %q, want J99 (must match the top-level property)", got)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := readProperty(node, "Reference"); got != "J1" {
		t.Fatalf("top-level Reference property after undo = %q, want J1", got)
	}
	if got := readInstanceReferenceForTest(t, node); got != "J1" {
		t.Fatalf("instances/project/path/reference after undo = %q, want J1 (must match the top-level property)", got)
	}
}

func readInstanceReferenceForTest(t *testing.T, sym kicad.Node) string {
	t.Helper()
	inst := sym.Child("instances")
	if inst.IsNil() {
		t.Fatal("symbol has no (instances ...) block")
	}
	proj := inst.Child("project")
	if proj.IsNil() {
		t.Fatal("(instances ...) has no (project ...) child")
	}
	path := proj.Child("path")
	if path.IsNil() {
		t.Fatal("(project ...) has no (path ...) child")
	}
	ref := path.Child("reference")
	if ref.IsNil() || ref.NumChildren() < 2 {
		t.Fatal("(path ...) has no (reference ...) child")
	}
	return kicad.AtomValue(ref.ChildAt(1))
}

// TestClearUndoHistoryDiscardsBothStacks is session.Session's own
// TestClearUndoHistoryDiscardsBothStacks, mirrored here for schsession's
// independent undo/redo stacks (see session.Session.ClearUndoHistory's doc
// comment for the ISS-07 rationale this guards).
func TestClearUndoHistoryDiscardsBothStacks(t *testing.T) {
	s := newTestSession(t, testSchematic())

	if err := s.Apply(testSymbolUUID, MoveCommand{X: 15, Y: 25}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Redo(); err != nil {
		t.Fatalf("Redo before ClearUndoHistory: %v (want it to succeed, proving the redo stack was non-empty)", err)
	}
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
