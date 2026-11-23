package kicad

import (
	"context"
	"os"
	"testing"
)

func parseCorpusSchematic(t *testing.T, filename string) *Document {
	t.Helper()
	src, err := os.ReadFile("../../testdata/schematics/" + filename)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", filename, err)
	}
	doc, err := ParseAsSchematic(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return doc
}

// TestDetectSchematicIdentityStyle_FindsRealSchematicConvention is a
// regression test for a real bug (schsession.CreateSymbol originally
// called the PCB-side DetectIdentityStyle directly against a schematic
// document): DetectIdentityStyle only scans PCB-specific top-level kinds
// (footprint/segment/via/zone/gr_line/gr_text), none of which a schematic
// document has at all, so it always fell through to its "no indexed node
// found" default (quoted uuid) regardless of what convention the real
// file actually used. DetectSchematicIdentityStyle must find the real
// convention instead.
func TestDetectSchematicIdentityStyle_FindsRealSchematicConvention(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")

	pcbSide := DetectIdentityStyle(doc.Root())
	schSide := DetectSchematicIdentityStyle(doc.Root())

	if pcbSide.Quoted != true || pcbSide.FieldName != "uuid" {
		t.Fatalf("test assumption violated: DetectIdentityStyle against a schematic should hit its own no-match default (quoted uuid), got %+v", pcbSide)
	}
	// complex_hierarchy.kicad_sch's own real wire/junction/symbol nodes use
	// bare (unquoted) uuid values (verified directly: e.g. line 493's real
	// wire `(uuid 034634e9-549f-4ce5-b63e-bf0169cac132)`, no quotes).
	if schSide.Quoted {
		t.Errorf("DetectSchematicIdentityStyle.Quoted = true, want false (this real file's own convention is unquoted)")
	}
	if schSide.FieldName != "uuid" {
		t.Errorf("DetectSchematicIdentityStyle.FieldName = %q, want uuid", schSide.FieldName)
	}
}

// TestNewWireThenDeleteRoundTripsToOriginal mirrors
// TestCreateSegmentThenDeleteRoundTripsToOriginal for the schematic side's
// first new node type.
func TestNewWireThenDeleteRoundTripsToOriginal(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	original := Serialize(doc)
	style := DetectIdentityStyle(doc.Root())

	w := doc.NewWire(10, 20, 30, 40, NewUUID(), style)
	AppendTopLevel(doc.Root(), w)
	if Serialize(doc) == original {
		t.Fatal("Serialize after AppendChild is identical to the original")
	}

	if _, ok := RemoveChild(doc.Root(), w); !ok {
		t.Fatal("RemoveChild did not find the just-appended wire")
	}
	if restored := Serialize(doc); restored != original {
		t.Errorf("create-then-delete did not round-trip to the original (len %d vs %d)", len(restored), len(original))
	}
}

func TestNewWire_Shape(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	w := doc.NewWire(1, 2, 3, 4, "test-uuid", style)

	if w.Head() != "wire" {
		t.Fatalf("Head() = %q, want wire", w.Head())
	}
	pts := w.Child("pts")
	xyCount := 0
	for c := range pts.Children() {
		if c.Head() == "xy" {
			xyCount++
		}
	}
	if pts.IsNil() || xyCount != 2 {
		t.Fatalf("pts = %v, want 2 (xy ...) children, got %d", pts, xyCount)
	}
	if w.Child("stroke").IsNil() {
		t.Fatal("missing (stroke ...)")
	}
	if id := NodeIdentity(w); id != "test-uuid" {
		t.Errorf("NodeIdentity = %q, want test-uuid", id)
	}
}

func TestNewJunction_Shape(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	j := doc.NewJunction(5, 6, "j-uuid", style)

	if j.Head() != "junction" {
		t.Fatalf("Head() = %q, want junction", j.Head())
	}
	at := j.Child("at")
	if at.IsNil() || at.NumChildren() != 3 {
		t.Fatalf("at = %v, want (at x y)", at)
	}
	if j.Child("diameter").IsNil() {
		t.Fatal("missing (diameter ...)")
	}
	if NodeIdentity(j) != "j-uuid" {
		t.Errorf("NodeIdentity mismatch")
	}
}

func TestNewNoConnect_Shape(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	nc := doc.NewNoConnect(7, 8, "nc-uuid", style)
	if nc.Head() != "no_connect" {
		t.Fatalf("Head() = %q, want no_connect", nc.Head())
	}
	if NodeIdentity(nc) != "nc-uuid" {
		t.Errorf("NodeIdentity mismatch")
	}
}

func TestNewLabel_Shape(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	l := doc.NewLabel("NET1", 1, 2, 90, "l-uuid", style)
	if l.Head() != "label" {
		t.Fatalf("Head() = %q, want label", l.Head())
	}
	if l.NumChildren() < 2 || AtomValue(l.ChildAt(1)) != "NET1" {
		t.Fatalf("label text = %q, want NET1", AtomValue(l.ChildAt(1)))
	}
	if l.Child("effects").IsNil() {
		t.Fatal("missing (effects ...)")
	}
	if NodeIdentity(l) != "l-uuid" {
		t.Errorf("NodeIdentity mismatch")
	}
}

// TestSchAtNode_AlwaysThreeArgs is a regression test for a real bug found
// via real Docker-backed kicad-cli verification (Phase 3 slice 5): a
// schematic symbol's own placement `(at ...)`, a property's own `(at ...)`,
// and a label's own `(at ...)` must ALWAYS carry all three arguments, even
// when angle is 0 -- unlike a PCB footprint's own `(at ...)` (NewAtNode),
// which correctly omits a zero angle. Reusing NewAtNode for the schematic
// side produced a 2-argument `(at X Y)` real kicad-cli's own schematic
// loader rejects outright ("Failed to load schematic", exit 3). Verified
// against real corpus files (create_sch.go's schAtNode doc comment cites
// the exact lines), asserted here as a permanent guard against
// reintroducing NewAtNode on this side.
func TestSchAtNode_AlwaysThreeArgs(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())

	sym := doc.NewSymbolInstance(NewSymbolInstanceParams{
		LibID: "Device:R", X: 10, Y: 20, Angle: 0, Unit: 1,
		Reference: "R1", Value: "10k", ProjectName: "p", RootSheetUUID: "root-uuid",
	}, "sym-uuid", style)
	if at := sym.Child("at"); at.IsNil() || at.NumChildren() != 4 {
		t.Fatalf("symbol's own (at ...) has %d children, want 4 (head + 3 args)", at.NumChildren())
	}
	for c := range sym.Children() {
		if c.Head() != "property" || c.NumChildren() < 2 {
			continue
		}
		if at := c.Child("at"); at.IsNil() || at.NumChildren() != 4 {
			t.Errorf("property %s's (at ...) has %d children, want 4", AtomValue(c.ChildAt(1)), at.NumChildren())
		}
	}

	label := doc.NewLabel("NET1", 1, 2, 0, "l-uuid", style)
	if at := label.Child("at"); at.IsNil() || at.NumChildren() != 4 {
		t.Fatalf("label's own (at ...) has %d children, want 4", at.NumChildren())
	}
}

// TestNewSymbolInstance_Shape verifies structural correctness of the
// placed-instance constructor's real, verified shape (create_sch.go's own
// doc comment cites complex_hierarchy.kicad_sch lines 675-699).
func TestNewSymbolInstance_Shape(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())

	sym := doc.NewSymbolInstance(NewSymbolInstanceParams{
		LibID: "Device:R", X: 10, Y: 20, Angle: 90, Mirror: "y", Unit: 1,
		Reference: "R1", Value: "10k", Footprint: "", Datasheet: "",
		Pins:        []SymbolPin{{Number: "1", Identity: "pin1-uuid"}, {Number: "2", Identity: "pin2-uuid"}},
		ProjectName: "proj-123",
	}, "sym-uuid", style)

	if sym.Head() != "symbol" {
		t.Fatalf("Head() = %q, want symbol", sym.Head())
	}
	if lib := sym.Child("lib_id"); lib.IsNil() || AtomValue(lib.ChildAt(1)) != "Device:R" {
		t.Fatalf("lib_id missing or wrong")
	}
	if m := sym.Child("mirror"); m.IsNil() || AtomValue(m.ChildAt(1)) != "y" {
		t.Fatalf("mirror missing or wrong")
	}
	if u := sym.Child("unit"); u.IsNil() || AtomValue(u.ChildAt(1)) != "1" {
		t.Fatalf("unit missing or wrong")
	}
	if NodeIdentity(sym) != "sym-uuid" {
		t.Errorf("NodeIdentity mismatch")
	}

	var refFound, valFound bool
	pinCount := 0
	for c := range sym.Children() {
		if c.Head() != "property" {
			if c.Head() == "pin" {
				pinCount++
				if AtomValue(c.ChildAt(1)) == "" {
					t.Error("pin with empty number")
				}
				if NodeIdentity(c) == "" {
					t.Error("pin with no identity")
				}
			}
			continue
		}
		if c.NumChildren() < 3 {
			continue
		}
		name, val := AtomValue(c.ChildAt(1)), AtomValue(c.ChildAt(2))
		switch name {
		case "Reference":
			refFound = true
			if val != "R1" {
				t.Errorf("Reference = %q, want R1", val)
			}
		case "Value":
			valFound = true
			if val != "10k" {
				t.Errorf("Value = %q, want 10k", val)
			}
		}
	}
	if !refFound || !valFound {
		t.Fatal("missing Reference or Value property")
	}
	if pinCount != 2 {
		t.Fatalf("pin count = %d, want 2", pinCount)
	}

	inst := sym.Child("instances")
	if inst.IsNil() {
		t.Fatal("missing (instances ...)")
	}
	proj := inst.Child("project")
	if proj.IsNil() || AtomValue(proj.ChildAt(1)) != "proj-123" {
		t.Fatal("instances/project label missing or wrong")
	}
	path := proj.Child("path")
	if path.IsNil() || AtomValue(path.ChildAt(1)) != "/" {
		t.Fatal("instances/project/path missing or wrong")
	}
}

// TestNewSymbolInstanceThenDeleteRoundTripsToOriginal mirrors the segment
// create-then-delete round-trip test for the richest new node type.
func TestNewSymbolInstanceThenDeleteRoundTripsToOriginal(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	original := Serialize(doc)
	style := DetectIdentityStyle(doc.Root())

	sym := doc.NewSymbolInstance(NewSymbolInstanceParams{
		LibID: "Device:R", X: 1, Y: 2, Unit: 1, Reference: "R99", Value: "1k",
		Pins:        []SymbolPin{{Number: "1", Identity: NewUUID()}, {Number: "2", Identity: NewUUID()}},
		ProjectName: "p",
	}, NewUUID(), style)
	AppendTopLevel(doc.Root(), sym)
	if Serialize(doc) == original {
		t.Fatal("Serialize after AppendChild is identical to the original")
	}
	if _, ok := RemoveChild(doc.Root(), sym); !ok {
		t.Fatal("RemoveChild did not find the just-appended symbol")
	}
	if restored := Serialize(doc); restored != original {
		t.Errorf("create-then-delete did not round-trip to the original (len %d vs %d)", len(restored), len(original))
	}
}
