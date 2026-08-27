package footprintlib

import (
	"context"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// mustBoard returns an empty board document to copy instantiated footprints
// into: Instantiate allocates into a destination document's arena, so every
// test needs one.
func mustBoard(t *testing.T) *kicad.Document {
	t.Helper()
	doc, err := kicad.NewBlankBoard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestInstantiate_ReturnsInsertableSubtree(t *testing.T) {
	lib := mustLoad(t)
	const id = "Resistor_SMD:R_0805_2012Metric"

	board := mustBoard(t)
	node, err := lib.Instantiate(board, id)
	if err != nil {
		t.Fatal(err)
	}

	if node.Head() != "footprint" {
		t.Fatalf("Instantiate returned head %q, want \"footprint\"", node.Head())
	}
	if got := kicad.AtomValue(node.ChildAt(1)); got != id {
		t.Fatalf("lib_id = %q, want %q", got, id)
	}

	// The subtree must be independently structurally valid: serializing it
	// alone must produce a well-formed, parseable S-expression starting
	// with the rewritten lib_id.
	serialized := kicad.SerializeNode(node)
	wantPrefix := `(footprint "` + id + `"`
	if !strings.HasPrefix(serialized, wantPrefix) {
		n := len(serialized)
		if n > 80 {
			n = 80
		}
		t.Fatalf("serialized subtree prefix = %q, want prefix %q", serialized[:n], wantPrefix)
	}
	// And it must itself re-parse cleanly (proves it's not just plausible
	// text but an actually well-formed S-expression).
	if _, err := parseFootprintSource(serialized); err != nil {
		t.Fatalf("Instantiate's output does not re-parse: %v", err)
	}

	// Everything except the rewritten lib_id atom must be byte-identical to
	// the original library file's own subtree -- Instantiate must not
	// mutate geometry, descr, tags, or anything else it isn't documented to
	// change.
	fp, err := lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, head := range []string{"descr", "tags", "attr", "layer"} {
		origSer := kicad.SerializeNode(fp.root.Child(head))
		cloneSer := kicad.SerializeNode(node.Child(head))
		if origSer != cloneSer {
			t.Errorf("%s subtree changed by Instantiate:\norig:  %q\nclone: %q", head, origSer, cloneSer)
		}
	}
	origPadCount, clonePadCount := 0, 0
	for c := range fp.root.Children() {
		if c.Head() == "pad" {
			origPadCount++
		}
	}
	for c := range node.Children() {
		if c.Head() == "pad" {
			clonePadCount++
		}
	}
	if origPadCount != clonePadCount || origPadCount == 0 {
		t.Fatalf("pad count changed: orig=%d clone=%d", origPadCount, clonePadCount)
	}
}

func TestInstantiate_ReturnsIndependentDeepClone(t *testing.T) {
	lib := mustLoad(t)
	const id = "Resistor_SMD:R_0805_2012Metric"

	board := mustBoard(t)
	node, err := lib.Instantiate(board, id)
	if err != nil {
		t.Fatal(err)
	}
	node.ChildAt(1).SetRaw(`"mutated"`)
	// A first pad's position, too, to make sure children are independently
	// cloned, not shallow-shared.
	for c := range node.Children() {
		if c.Head() == "pad" {
			if at := c.Child("at"); !at.IsNil() && at.NumChildren() >= 2 {
				at.ChildAt(1).SetRaw("999")
			}
			break
		}
	}

	node2, err := lib.Instantiate(board, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := kicad.AtomValue(node2.ChildAt(1)); got != id {
		t.Fatalf("mutating one Instantiate result affected a later call: lib_id = %q, want %q", got, id)
	}
	for c := range node2.Children() {
		if c.Head() == "pad" {
			if at := c.Child("at"); !at.IsNil() && at.NumChildren() >= 2 {
				if at.ChildAt(1).Raw() == "999" {
					t.Fatal("mutating one Instantiate result's pad position affected a later call")
				}
			}
			break
		}
	}

	fp, err := lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if kicad.AtomValue(fp.root.ChildAt(1)) != fp.Name {
		t.Fatal("mutating an Instantiate result affected the library's own stored copy")
	}
}

func TestInstantiate_NotFound(t *testing.T) {
	board := mustBoard(t)
	lib := mustLoad(t)
	node, err := lib.Instantiate(board, "Nonexistent_Library:NoSuchFootprint")
	if err != ErrNotFound {
		t.Fatalf("Instantiate(missing) error = %v, want ErrNotFound", err)
	}
	if !node.IsNil() {
		t.Fatalf("Instantiate(missing) node = %v, want nil", node)
	}
}

func TestIdentityNodes_FindsRealSubElementIdentities(t *testing.T) {
	board := mustBoard(t)
	lib := mustLoad(t)
	node, err := lib.Instantiate(board, "Resistor_SMD:R_0805_2012Metric")
	if err != nil {
		t.Fatal(err)
	}

	ids := IdentityNodes(node)
	if len(ids) == 0 {
		t.Fatal("expected at least one identity node (this real footprint's fp_text/fp_line/pad all carry (tstamp ...))")
	}
	for _, n := range ids {
		if n.Head() != "uuid" && n.Head() != "tstamp" {
			t.Fatalf("IdentityNodes returned a non-identity node: head %q", n.Head())
		}
		if n.NumChildren() < 2 {
			t.Fatalf("identity node %q has no value child", n.Head())
		}
	}

	// A library footprint's own top-level node must never itself carry (or
	// be returned as) an identity node -- verified: real library files
	// never have one; it's only assigned once placed on a board.
	if !node.Child("uuid").IsNil() || !node.Child("tstamp").IsNil() {
		t.Fatal("unexpected top-level identity node on a library footprint subtree")
	}
}

// TestIdentityNodes_HandlesRealFootprintsMissingSomeIdentities verifies
// against a real, verified example (SOIC-8_3.9x4.9mm_P1.27mm.kicad_mod,
// whose fp_text sub-elements carry no (tstamp) at all in the real seed
// file) that IdentityNodes tolerates partial/absent identity gracefully --
// no panic, just fewer results -- rather than assuming every sub-element
// always has one.
func TestIdentityNodes_HandlesRealFootprintsMissingSomeIdentities(t *testing.T) {
	board := mustBoard(t)
	lib := mustLoad(t)
	const id = "Package_SO:SOIC-8_3.9x4.9mm_P1.27mm"

	fp, err := lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	fpTextHasNoTstamp := false
	for c := range fp.root.Children() {
		if c.Head() == "fp_text" && c.Child("tstamp").IsNil() {
			fpTextHasNoTstamp = true
		}
	}
	if !fpTextHasNoTstamp {
		t.Skip("seed file's fp_text nodes now all carry tstamp -- assumption this test checks no longer holds, nothing to verify")
	}

	node, err := lib.Instantiate(board, id)
	if err != nil {
		t.Fatal(err)
	}
	// Must not panic; may legitimately return fewer identity nodes than
	// there are sub-elements.
	_ = IdentityNodes(node)
}
