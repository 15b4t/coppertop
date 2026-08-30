package schsession

import (
	"context"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestCreateWireThenUndoRoundTrips(t *testing.T) {
	src := testSchematic()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateWire(id, CreateWireParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Index[id]; !ok {
		t.Fatal("created wire not indexed")
	}

	targetUUID, action, _, err := s.Undo()
	if err != nil {
		t.Fatal(err)
	}
	if targetUUID != id || action != ActionDeleteObject {
		t.Fatalf("Undo target/action = %s/%s, want %s/%s", targetUUID, action, id, ActionDeleteObject)
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Errorf("create-then-undo did not round-trip to the original")
	}
}

func TestCreateJunctionAndNoConnectAndLabel(t *testing.T) {
	s := newTestSession(t, testSchematic())

	jID := kicad.NewUUID()
	if err := s.CreateJunction(jID, CreateJunctionParams{X: 1, Y: 2}); err != nil {
		t.Fatal(err)
	}
	if s.Index[jID].Head() != "junction" {
		t.Fatal("junction not indexed correctly")
	}

	ncID := kicad.NewUUID()
	if err := s.CreateNoConnect(ncID, CreateNoConnectParams{X: 3, Y: 4}); err != nil {
		t.Fatal(err)
	}
	if s.Index[ncID].Head() != "no_connect" {
		t.Fatal("no_connect not indexed correctly")
	}

	lID := kicad.NewUUID()
	if err := s.CreateLabel(lID, CreateLabelParams{Text: "NET1", X: 5, Y: 6, Angle: 0}); err != nil {
		t.Fatal(err)
	}
	if s.Index[lID].Head() != "label" {
		t.Fatal("label not indexed correctly")
	}
	if got := kicad.AtomValue(s.Index[lID].ChildAt(1)); got != "NET1" {
		t.Fatalf("label text = %q, want NET1", got)
	}
}

// TestCreateSymbol_FirstPlacementSeedsLibSymbolsCache verifies CREATE_SYMBOL
// against the real hosted library (internal/symbollib): placing "Device:R"
// for the first time in a document with no lib_symbols cache yet must
// create one and populate it, and the placed instance's own real pins must
// be wired up from the real library definition.
func TestCreateSymbol_FirstPlacementSeedsLibSymbolsCache(t *testing.T) {
	s := newRealCorpusSession(t, "Arduino_Uno.kicad_sch")

	if hasLibSymbol(s.Doc.Root(), "Device:R") {
		t.Skip("Device:R already cached in this corpus file -- nothing new to verify")
	}

	id := kicad.NewUUID()
	if err := s.CreateSymbol(id, CreateSymbolParams{SymbolID: "Device:R", X: 100, Y: 100, Unit: 1}); err != nil {
		t.Fatalf("CreateSymbol: %v", err)
	}

	node, ok := s.Index[id]
	if !ok || node.Head() != "symbol" {
		t.Fatal("placed symbol not indexed")
	}
	if !hasLibSymbol(s.Doc.Root(), "Device:R") {
		t.Fatal("lib_symbols cache was not populated with Device:R")
	}
	if got := readProperty(node, "Reference"); got != "R1" {
		t.Fatalf("auto-assigned Reference = %q, want R1 (first R placed)", got)
	}

	pinCount := 0
	for c := range node.Children() {
		if c.Head() == "pin" {
			pinCount++
			if kicad.NodeIdentity(c) == "" {
				t.Error("placed pin has no identity")
			}
		}
	}
	if pinCount != 2 {
		t.Fatalf("placed R instance has %d pins, want 2", pinCount)
	}

	// Byte-exact round trip through re-parse: the mutated document must
	// still be a well-formed, re-parseable .kicad_sch (T-1's shape, applied
	// to a freshly authored file rather than an uploaded one).
	serialized := kicad.Serialize(s.Doc)
	if _, err := kicad.ParseAs(context.Background(), serialized, kicad.RootKiCadSch); err != nil {
		t.Fatalf("mutated document does not re-parse: %v", err)
	}
}

// TestCreateSymbol_SecondPlacementReusesCache verifies the second placement
// of the same SymbolID does NOT add a duplicate lib_symbols entry, and
// gets the next auto-assigned reference.
func TestCreateSymbol_SecondPlacementReusesCache(t *testing.T) {
	s := newRealCorpusSession(t, "Arduino_Uno.kicad_sch")

	id1 := kicad.NewUUID()
	if err := s.CreateSymbol(id1, CreateSymbolParams{SymbolID: "Device:R", X: 100, Y: 100, Unit: 1}); err != nil {
		t.Fatal(err)
	}
	libSymbols := findLibSymbols(s.Doc.Root())
	countBefore := 0
	for c := range libSymbols.Children() {
		if c.Head() == "symbol" {
			countBefore++
		}
	}

	id2 := kicad.NewUUID()
	if err := s.CreateSymbol(id2, CreateSymbolParams{SymbolID: "Device:R", X: 200, Y: 200, Unit: 1}); err != nil {
		t.Fatal(err)
	}
	countAfter := 0
	for c := range libSymbols.Children() {
		if c.Head() == "symbol" {
			countAfter++
		}
	}
	if countAfter != countBefore {
		t.Fatalf("lib_symbols entry count changed from %d to %d on a second placement of the same symbol", countBefore, countAfter)
	}

	ref2 := readProperty(s.Index[id2], "Reference")
	if ref2 == "R1" || ref2 == "" {
		t.Fatalf("second placement's auto-assigned reference = %q, want a fresh reference distinct from the first", ref2)
	}
}

func TestCreateSymbol_UnknownSymbolID(t *testing.T) {
	s := newRealCorpusSession(t, "Arduino_Uno.kicad_sch")
	err := s.CreateSymbol(kicad.NewUUID(), CreateSymbolParams{SymbolID: "Nonexistent:Part", X: 0, Y: 0})
	if err != ErrUnknownSymbol {
		t.Fatalf("error = %v, want ErrUnknownSymbol", err)
	}
}

func TestDeleteObjectThenUndo(t *testing.T) {
	s := newTestSession(t, testSchematic())
	original := kicad.Serialize(s.Doc)

	if err := s.DeleteObject(testSymbolUUID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Index[testSymbolUUID]; ok {
		t.Fatal("symbol still indexed after delete")
	}

	targetUUID, action, _, err := s.Undo()
	if err != nil {
		t.Fatal(err)
	}
	if targetUUID != testSymbolUUID || action != ActionCreateSymbol {
		t.Fatalf("Undo target/action = %s/%s, want %s/%s", targetUUID, action, testSymbolUUID, ActionCreateSymbol)
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("delete-then-undo did not round-trip to the original")
	}
}
