package kicad

import (
	"context"
	"testing"
)

// TestNewBlankSchematicParsesAndRoundTrips mirrors
// TestNewBlankBoardParsesAndRoundTrips for the schematic-side template.
func TestNewBlankSchematicParsesAndRoundTrips(t *testing.T) {
	doc, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic: %v", err)
	}
	if doc.Root().Head() != "kicad_sch" {
		t.Fatalf("root head = %q, want kicad_sch", doc.Root().Head())
	}

	got := Serialize(doc)
	doc2, err := ParseAs(context.Background(), got, RootKiCadSch)
	if err != nil {
		t.Fatalf("re-parsing serialized output: %v", err)
	}
	got2 := Serialize(doc2)
	if got != got2 {
		t.Fatalf("blank schematic template does not round-trip byte-exactly")
	}
}

// TestNewBlankSchematicHasNoContent confirms the template is actually
// empty in the sense that matters: no symbol/wire/junction/label/
// no_connect/text node, and an empty lib_symbols cache.
func TestNewBlankSchematicHasNoContent(t *testing.T) {
	doc, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic: %v", err)
	}

	disallowed := map[string]bool{
		"symbol": true, "wire": true, "junction": true, "no_connect": true,
		"label": true, "text": true, "sheet": true,
	}
	for c := range doc.Root().Children() {
		if c.Kind() != KindList {
			continue
		}
		if disallowed[c.Head()] {
			t.Fatalf("blank schematic template unexpectedly contains a %q node", c.Head())
		}
	}

	libSymbols := doc.Root().Child("lib_symbols")
	if libSymbols.IsNil() {
		t.Fatal("blank schematic template has no (lib_symbols ...) node at all")
	}
	for c := range libSymbols.Children() {
		if c.Kind() == KindList {
			t.Fatalf("blank schematic template's lib_symbols unexpectedly has a cached %q entry", c.Head())
		}
	}
}

// TestNewBlankSchematicVersionIsSupported mirrors
// TestNewBlankBoardVersionIsSupported.
func TestNewBlankSchematicVersionIsSupported(t *testing.T) {
	doc, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic: %v", err)
	}
	v := doc.Root().Child("version")
	if v.IsNil() || v.NumChildren() < 2 {
		t.Fatalf("blank schematic template has no (version ...) node")
	}
	version := v.ChildAt(1).Raw()
	if !IsSupportedSchematicVersion(version) {
		t.Fatalf("blank schematic template version %q is not on the write-access allowlist", version)
	}
}

// TestNewBlankSchematicIndexes mirrors TestNewBlankBoardIndexes.
func TestNewBlankSchematicIndexes(t *testing.T) {
	doc, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic: %v", err)
	}
	idx := BuildSchematicIndex(doc.Root())
	if len(idx) != 0 {
		t.Fatalf("expected an empty index for a schematic with no indexable nodes, got %d entries", len(idx))
	}
}

// TestNewBlankSchematicGeneratesFreshUUIDPerCall confirms each call gets
// its own real per-document identity (schsession's rootSheetUUID()) rather
// than a fixed value baked into the static template -- a second blank
// schematic project sharing the first's root uuid would collide once a
// symbol is ever placed in both.
func TestNewBlankSchematicGeneratesFreshUUIDPerCall(t *testing.T) {
	doc1, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic (1): %v", err)
	}
	doc2, err := NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic (2): %v", err)
	}
	u1 := AtomValue(doc1.Root().Child("uuid").ChildAt(1))
	u2 := AtomValue(doc2.Root().Child("uuid").ChildAt(1))
	if u1 == "" || u2 == "" {
		t.Fatal("expected non-empty root uuids")
	}
	if u1 == u2 {
		t.Fatalf("two independent NewBlankSchematic calls produced the same root uuid %q", u1)
	}
}
