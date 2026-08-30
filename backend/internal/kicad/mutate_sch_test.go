package kicad

import "testing"

func TestSetMirror_AddsChangesAndClears(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	sym := doc.NewSymbolInstance(NewSymbolInstanceParams{
		LibID: "Device:R", X: 1, Y: 2, Unit: 1, Reference: "R1", Value: "1k", ProjectName: "p",
	}, "u1", style)

	if prev, err := SetMirror(sym, "y"); err != nil || prev != "" {
		t.Fatalf("SetMirror(y) prev=%q err=%v, want \"\" nil", prev, err)
	}
	if m := sym.Child("mirror"); m.IsNil() || AtomValue(m.ChildAt(1)) != "y" {
		t.Fatal("mirror not set to y")
	}

	if prev, err := SetMirror(sym, "x"); err != nil || prev != "y" {
		t.Fatalf("SetMirror(x) prev=%q err=%v, want \"y\" nil", prev, err)
	}
	if m := sym.Child("mirror"); m.IsNil() || AtomValue(m.ChildAt(1)) != "x" {
		t.Fatal("mirror not changed to x")
	}

	if prev, err := SetMirror(sym, ""); err != nil || prev != "x" {
		t.Fatalf("SetMirror(\"\") prev=%q err=%v, want \"x\" nil", prev, err)
	}
	if !sym.Child("mirror").IsNil() {
		t.Fatal("mirror node not removed by SetMirror(\"\")")
	}
}

func TestRestoreMirror_UndoesSetMirror(t *testing.T) {
	doc := parseCorpusSchematic(t, "complex_hierarchy.kicad_sch")
	style := DetectIdentityStyle(doc.Root())
	sym := doc.NewSymbolInstance(NewSymbolInstanceParams{
		LibID: "Device:R", X: 1, Y: 2, Unit: 1, Reference: "R1", Value: "1k", ProjectName: "p",
	}, "u1", style)
	before := SerializeNode(sym)

	prev, err := SetMirror(sym, "y")
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreMirror(sym, prev); err != nil {
		t.Fatal(err)
	}
	if after := SerializeNode(sym); after != before {
		t.Fatalf("RestoreMirror did not round-trip:\nbefore: %q\nafter:  %q", before, after)
	}
}
