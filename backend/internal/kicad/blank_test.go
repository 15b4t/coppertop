package kicad

import (
	"context"
	"testing"
)

// TestNewBlankBoardParsesAndRoundTrips confirms the embedded skeleton is
// itself a valid, byte-exact-round-tripping .kicad_pcb -- the same T-1
// discipline every other seed/corpus file in this project is held to,
// applied here since this file ships as production seed content, not just
// a test fixture.
func TestNewBlankBoardParsesAndRoundTrips(t *testing.T) {
	doc, err := NewBlankBoard(context.Background())
	if err != nil {
		t.Fatalf("NewBlankBoard: %v", err)
	}
	if doc.Root().Head() != "kicad_pcb" {
		t.Fatalf("root head = %q, want kicad_pcb", doc.Root().Head())
	}

	got := Serialize(doc)
	doc2, err := ParseAsPCB(context.Background(), got)
	if err != nil {
		t.Fatalf("re-parsing serialized output: %v", err)
	}
	got2 := Serialize(doc2)
	if got != got2 {
		t.Fatalf("blank board template does not round-trip byte-exactly")
	}
}

// TestNewBlankBoardHasNoGeometryOrComponents confirms the template is
// actually empty in the sense that matters: no footprint/segment/via/
// zone/graphic node, and nothing beyond the implicit "no net" declaration
// -- guarding against a future accidental re-derivation from a populated
// board that forgets to strip content.
func TestNewBlankBoardHasNoGeometryOrComponents(t *testing.T) {
	doc, err := NewBlankBoard(context.Background())
	if err != nil {
		t.Fatalf("NewBlankBoard: %v", err)
	}

	disallowed := map[string]bool{
		"footprint": true, "segment": true, "via": true, "zone": true,
		"gr_line": true, "gr_text": true, "gr_arc": true, "gr_poly": true,
		"gr_rect": true, "gr_circle": true, "dimension": true,
	}
	netCount := 0
	for c := range doc.Root().Children() {
		if c.Kind() != KindList {
			continue
		}
		if disallowed[c.Head()] {
			t.Fatalf("blank board template unexpectedly contains a %q node", c.Head())
		}
		if c.Head() == "net" {
			netCount++
		}
	}
	if netCount != 1 {
		t.Fatalf("expected exactly one net declaration (net 0, the implicit no-net), got %d", netCount)
	}
}

// TestNewBlankBoardVersionIsSupported confirms the template's own declared
// version is on the write-access allowlist -- a blank board that's
// read-only from the moment it's created would defeat the whole point.
func TestNewBlankBoardVersionIsSupported(t *testing.T) {
	doc, err := NewBlankBoard(context.Background())
	if err != nil {
		t.Fatalf("NewBlankBoard: %v", err)
	}
	v := doc.Root().Child("version")
	if v.IsNil() || v.NumChildren() < 2 {
		t.Fatalf("blank board template has no (version ...) node")
	}
	version := v.ChildAt(1).Raw()
	if !IsSupportedVersion(version) {
		t.Fatalf("blank board template version %q is not on the write-access allowlist", version)
	}
}

// TestNewBlankBoardIndexes confirms BuildFullIndex -- what internal/session
// actually uses -- runs cleanly against a board with nothing to index,
// rather than assuming an empty document is a degenerate case nothing
// exercises.
func TestNewBlankBoardIndexes(t *testing.T) {
	doc, err := NewBlankBoard(context.Background())
	if err != nil {
		t.Fatalf("NewBlankBoard: %v", err)
	}
	idx := BuildFullIndex(doc.Root())
	if len(idx) != 0 {
		t.Fatalf("expected an empty index for a board with no indexable nodes, got %d entries", len(idx))
	}
}
