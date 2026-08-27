package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// testFootprintID is a real footprint seeded into the hosted library
// (backend/internal/footprintlib/seed/Resistor_SMD.pretty/
// R_0805_2012Metric.kicad_mod) -- not a synthetic fixture.
const testFootprintID = "Resistor_SMD:R_0805_2012Metric"

func TestCreateFootprintAssignsIdentityAndIndexesIt(t *testing.T) {
	s := newTestSession(t, testBoard())

	id := kicad.NewUUID()
	if err := s.CreateFootprint(id, CreateFootprintParams{FootprintID: testFootprintID, X: 50, Y: 60}); err != nil {
		t.Fatalf("CreateFootprint: %v", err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("created footprint is not indexed by its identity")
	}
	if node.Head() != "footprint" {
		t.Errorf("indexed node Head() = %q, want footprint", node.Head())
	}
	x, y, _, err := kicad.AtPosition(node)
	if err != nil {
		t.Fatalf("AtPosition: %v", err)
	}
	if x != 50 || y != 60 {
		t.Errorf("placed footprint x,y = %v,%v, want 50,60", x, y)
	}
	if got := strings.Trim(node.ChildAt(1).Raw(), `"`); got != testFootprintID {
		t.Errorf("footprint name atom = %q, want %q", got, testFootprintID)
	}
	// stripLibraryOnlyFields: version/generator/tedit must not survive
	// onto a placed footprint (verified absent from every real placed
	// footprint in backend/testdata/boards/medium.kicad_pcb).
	for _, forbidden := range []string{"version", "generator", "tedit"} {
		if !node.Child(forbidden).IsNil() {
			t.Errorf("placed footprint still carries library-only (%s ...) node", forbidden)
		}
	}
}

func TestCreateFootprintAssignsFreshSubElementIdentities(t *testing.T) {
	s := newTestSession(t, testBoard())

	idA := kicad.NewUUID()
	if err := s.CreateFootprint(idA, CreateFootprintParams{FootprintID: testFootprintID, X: 10, Y: 10}); err != nil {
		t.Fatalf("CreateFootprint (a): %v", err)
	}
	idB := kicad.NewUUID()
	if err := s.CreateFootprint(idB, CreateFootprintParams{FootprintID: testFootprintID, X: 20, Y: 20}); err != nil {
		t.Fatalf("CreateFootprint (b): %v", err)
	}

	subIDsA := collectSubIdentityValues(t, s.Index[idA])
	subIDsB := collectSubIdentityValues(t, s.Index[idB])
	if len(subIDsA) == 0 {
		t.Fatal("expected at least one sub-element identity on a real Resistor_SMD footprint (pads)")
	}
	if len(subIDsA) != len(subIDsB) {
		t.Fatalf("sub-identity count mismatch between two placements of the same footprint: %d vs %d", len(subIDsA), len(subIDsB))
	}
	for i, a := range subIDsA {
		if a == subIDsB[i] {
			t.Errorf("two placements of the same footprint share a sub-element identity %q -- UUID-is-identity violated", a)
		}
	}
}

func collectSubIdentityValues(t *testing.T, footprint kicad.Node) []string {
	t.Helper()
	var out []string
	var walk func(n kicad.Node)
	walk = func(n kicad.Node) {
		if n.IsNil() || n.Kind() != kicad.KindList {
			return
		}
		if h := n.Head(); (h == "uuid" || h == "tstamp") && n.NumChildren() >= 2 {
			out = append(out, strings.Trim(n.ChildAt(1).Raw(), `"`))
			return
		}
		for c := range n.Children() {
			walk(c)
		}
	}
	for c := range footprint.Children() {
		walk(c)
	}
	return out
}

func TestCreateFootprintThenUndoRemovesItAndRoundTrips(t *testing.T) {
	src := testBoard()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateFootprint(id, CreateFootprintParams{FootprintID: testFootprintID, X: 30, Y: 40, Angle: 90}); err != nil {
		t.Fatalf("CreateFootprint: %v", err)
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
		t.Error("footprint still indexed after undo of its creation")
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("create-then-undo did not round-trip to the original board")
	}
}

func TestCreateFootprintUndoThenRedoRestoresIt(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateFootprint(id, CreateFootprintParams{FootprintID: testFootprintID, X: 30, Y: 40, Angle: 90}); err != nil {
		t.Fatalf("CreateFootprint: %v", err)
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
	if action != ActionCreateFootprint {
		t.Errorf("Redo action = %q, want %q", action, ActionCreateFootprint)
	}
	var p CreateFootprintParams
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatalf("unmarshaling redo params: %v", err)
	}
	if p.FootprintID != testFootprintID || p.X != 30 || p.Y != 40 || p.Angle != 90 || p.Layer != "F.Cu" {
		t.Errorf("Redo params = %+v, want the original create's fields", p)
	}
	if _, ok := s.Index[id]; !ok {
		t.Error("footprint not indexed after redo")
	}
	if got := kicad.Serialize(s.Doc); got != afterCreate {
		t.Error("redo did not reproduce the exact post-create state")
	}
}

func TestCreateFootprintUnknownIDIsRejected(t *testing.T) {
	s := newTestSession(t, testBoard())
	err := s.CreateFootprint(kicad.NewUUID(), CreateFootprintParams{FootprintID: "NoSuchLibrary:NoSuchFootprint", X: 0, Y: 0})
	if err != ErrUnknownFootprint {
		t.Errorf("CreateFootprint with unknown id: err = %v, want ErrUnknownFootprint", err)
	}
	if s.DocVersion != 0 {
		t.Errorf("DocVersion = %d, want 0 (rejected before any mutation)", s.DocVersion)
	}
}

func TestCreateFootprintBackLayerIsRejected(t *testing.T) {
	s := newTestSession(t, testBoard())
	err := s.CreateFootprint(kicad.NewUUID(), CreateFootprintParams{FootprintID: testFootprintID, X: 0, Y: 0, Layer: "B.Cu"})
	if err != ErrUnsupportedLayer {
		t.Errorf("CreateFootprint on B.Cu: err = %v, want ErrUnsupportedLayer", err)
	}
	if s.DocVersion != 0 {
		t.Errorf("DocVersion = %d, want 0 (rejected before any mutation)", s.DocVersion)
	}
}

func TestCreateFootprintZeroAngleOmitsAngleFromAtNode(t *testing.T) {
	s := newTestSession(t, testBoard())
	id := kicad.NewUUID()
	if err := s.CreateFootprint(id, CreateFootprintParams{FootprintID: testFootprintID, X: 5, Y: 5, Angle: 0}); err != nil {
		t.Fatalf("CreateFootprint: %v", err)
	}
	at := s.Index[id].Child("at")
	if at.IsNil() {
		t.Fatal("no (at ...) node on created footprint")
	}
	if got := at.NumChildren() - 1; got != 2 {
		t.Errorf("(at ...) has %d args, want 2 (angle omitted for 0deg, matching real corpus convention)", got)
	}
}
