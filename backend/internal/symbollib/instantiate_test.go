package symbollib

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schview"
)

// mustSchematic returns a real, already-parsed schematic document to copy
// instantiated symbols into -- Instantiate allocates into a destination
// document's arena, same reason footprintlib's own mustBoard test helper
// exists one phase earlier. Uses this project's own real corpus rather than
// a synthetic blank document (no schview.NewBlankSchematic exists, and a
// real document exercises CopyFrom against real arena state).
func mustSchematic(t *testing.T) *kicad.Document {
	t.Helper()
	src, err := os.ReadFile("../../testdata/schematics/Arduino_Uno.kicad_sch")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatal(err)
	}
	doc, err := schview.ParseSource(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestInstantiate_OrdinarySymbol_ReturnsInsertableSubtree(t *testing.T) {
	lib := mustLoad(t)
	const id = "Device:R"

	sch := mustSchematic(t)
	node, err := lib.Instantiate(sch, id)
	if err != nil {
		t.Fatal(err)
	}

	if node.Head() != "symbol" {
		t.Fatalf("Instantiate returned head %q, want \"symbol\"", node.Head())
	}
	if got := kicad.AtomValue(node.ChildAt(1)); got != id {
		t.Fatalf("name atom = %q, want %q", got, id)
	}

	serialized := strings.TrimSpace(kicad.SerializeNode(node))
	if !strings.HasPrefix(serialized, `(symbol "`+id+`"`) {
		t.Fatalf("serialized subtree does not start with the rewritten id: %q", serialized[:min(60, len(serialized))])
	}

	pinCount := 0
	for c := range node.Children() {
		if c.Head() != "symbol" {
			continue
		}
		for pin := range c.Children() {
			if pin.Head() == "pin" {
				pinCount++
			}
		}
	}
	if pinCount != 2 {
		t.Fatalf("cloned R symbol has %d real pins across its unit sub-blocks, want 2", pinCount)
	}
	if !node.Child("extends").IsNil() {
		t.Fatal("Device:R is not derived; clone should carry no (extends ...)")
	}
}

// TestInstantiate_DerivedSymbol_FlattensAncestorGraphics verifies the
// (extends "Parent") case (LM358 -> LM2904, see symbol.go's doc comments):
// the cloned node must carry LM2904's real pins/graphics relabeled under
// LM358's own name, and must NOT carry an (extends ...) node pointing at a
// definition dst will never have.
func TestInstantiate_DerivedSymbol_FlattensAncestorGraphics(t *testing.T) {
	lib := mustLoad(t)
	const id = "Amplifier_Operational:LM358"

	parent, err := lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if parent.UnitCount < 2 {
		t.Fatalf("test assumption violated: LM358 UnitCount = %d, want >= 2", parent.UnitCount)
	}

	sch := mustSchematic(t)
	node, err := lib.Instantiate(sch, id)
	if err != nil {
		t.Fatal(err)
	}

	if !node.Child("extends").IsNil() {
		t.Fatal("flattened derived symbol must not carry (extends ...) -- its target is not present in dst")
	}

	var unitNames []string
	pinCount := 0
	for c := range node.Children() {
		if c.Head() != "symbol" || c.NumChildren() < 2 {
			continue
		}
		unitNames = append(unitNames, kicad.AtomValue(c.ChildAt(1)))
		for pin := range c.Children() {
			if pin.Head() == "pin" {
				pinCount++
			}
		}
	}
	if len(unitNames) == 0 {
		t.Fatal("flattened LM358 clone has no nested unit sub-blocks at all")
	}
	for _, n := range unitNames {
		if !strings.HasPrefix(n, "LM358_") {
			t.Errorf("unit sub-block name %q was not relabeled to the LM358_ prefix", n)
		}
	}
	if pinCount == 0 {
		t.Fatal("flattened LM358 clone has zero real pins -- ancestor graphics were not spliced in")
	}

	// Must re-parse cleanly as a standalone subtree, and re-extracting it
	// with schview.ParseSymbolDef using the flattened symbol's own id/name
	// must find the same pins the flattening just spliced in -- proves the
	// flattened output is actually consumable by this project's own
	// existing extraction path, not just superficially well-formed.
	serialized := kicad.SerializeNode(node)
	if _, err := parseSymbolLibSource("flattened-lm358", "(kicad_symbol_lib (version 20220914) (generator x)\n"+serialized+"\n)"); err != nil {
		t.Fatalf("flattened clone does not re-parse as a standalone symbol library: %v", err)
	}
	redef := schview.ParseSymbolDef(id, node)
	if len(redef.Pins) != pinCount {
		t.Fatalf("re-extracting the flattened clone found %d pins, want %d", len(redef.Pins), pinCount)
	}
}

func TestInstantiate_ReturnsIndependentDeepClone(t *testing.T) {
	lib := mustLoad(t)
	const id = "Device:R"

	sch := mustSchematic(t)
	node, err := lib.Instantiate(sch, id)
	if err != nil {
		t.Fatal(err)
	}
	node.ChildAt(1).SetRaw(`"mutated"`)

	node2, err := lib.Instantiate(sch, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := kicad.AtomValue(node2.ChildAt(1)); got != id {
		t.Fatalf("mutating one Instantiate result affected a later call: name = %q, want %q", got, id)
	}

	sym, err := lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if kicad.AtomValue(sym.root.ChildAt(1)) != sym.Name {
		t.Fatal("mutating an Instantiate result affected the library's own stored copy")
	}
}

func TestInstantiate_NotFound(t *testing.T) {
	sch := mustSchematic(t)
	lib := mustLoad(t)
	node, err := lib.Instantiate(sch, "Nonexistent_Library:NoSuchSymbol")
	if err != ErrNotFound {
		t.Fatalf("Instantiate(missing) error = %v, want ErrNotFound", err)
	}
	if !node.IsNil() {
		t.Fatalf("Instantiate(missing) node = %v, want nil", node)
	}
}

func mustLoad(t *testing.T) *Library {
	t.Helper()
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return lib
}
