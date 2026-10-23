package kicad

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const flipTestBoard = `(kicad_pcb
  (footprint "Test:Part" (layer "F.Cu")
    (uuid "11111111-1111-1111-1111-111111111111")
    (at 10 20 30)
    (property "Reference" "R1" (at 0 -1.5 15) (layer "F.SilkS")
      (effects (font (size 1 1) (thickness 0.15))))
    (property "Value" "10k" (at 0 1.5) (layer "F.Fab")
      (effects (font (size 1 1) (thickness 0.15))))
    (fp_line (start -1 -1) (end 1 -1)
      (stroke (width 0.1) (type solid)) (layer "F.SilkS"))
    (fp_circle (center 0 0) (end 0.5 0)
      (stroke (width 0.1) (type solid)) (layer "F.SilkS"))
    (fp_poly (pts (xy 0 0) (xy 1 0) (xy 1 1))
      (stroke (width 0.1) (type solid)) (fill solid) (layer "F.CrtYd"))
    (pad "1" smd rect (at -1 0 45) (size 0.5 0.6) (layers "F.Cu" "F.Paste" "F.Mask")
      (net 1 "GND"))
    (pad "2" smd rect (at 1 0) (size 0.5 0.6) (layers "F.Cu" "F.Paste" "F.Mask")
      (net 2 "VCC"))
  )
)`

func mustParseFlipBoard(t *testing.T) (*Document, Node) {
	t.Helper()
	doc, err := ParseAsPCB(context.Background(), flipTestBoard)
	if err != nil {
		t.Fatal(err)
	}
	fp := BuildIndex(doc.Root())["11111111-1111-1111-1111-111111111111"]
	if fp.IsNil() {
		t.Fatal("test footprint not found by uuid")
	}
	return doc, fp
}

func TestFlipFootprintPositionUnchangedAngleTransformed(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}
	x, y, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if x != 10 || y != 20 {
		t.Errorf("position = (%v, %v), want unchanged (10, 20)", x, y)
	}
	if angle != 150 { // 180 - 30
		t.Errorf("angle = %v, want 150 (180 - 30)", angle)
	}
	if l := fp.Child("layer"); AtomValue(l.ChildAt(1)) != "B.Cu" {
		t.Errorf("layer = %q, want B.Cu", AtomValue(l.ChildAt(1)))
	}
}

func TestFlipPadNegatesYAndAngleSwapsLayers(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}

	var pad1 Node
	for c := range fp.Children() {
		if c.Kind() == KindList && c.Head() == "pad" && AtomValue(c.ChildAt(1)) == "1" {
			pad1 = c
		}
	}
	if pad1.IsNil() {
		t.Fatal("pad 1 not found")
	}
	x, y, angle, err := AtPosition(pad1)
	if err != nil {
		t.Fatal(err)
	}
	if x != -1 || y != 0 {
		t.Errorf("pad 1 position = (%v, %v), want (-1, 0)", x, y)
	}
	if angle != -45 {
		t.Errorf("pad 1 angle = %v, want -45", angle)
	}
	layers := pad1.Child("layers")
	got := []string{AtomValue(layers.ChildAt(1)), AtomValue(layers.ChildAt(2)), AtomValue(layers.ChildAt(3))}
	want := []string{"B.Cu", "B.Paste", "B.Mask"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("pad 1 layers[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFlipPadWithNoAngleStaysZero(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}
	var pad2 Node
	for c := range fp.Children() {
		if c.Kind() == KindList && c.Head() == "pad" && AtomValue(c.ChildAt(1)) == "2" {
			pad2 = c
		}
	}
	if pad2.IsNil() {
		t.Fatal("pad 2 not found")
	}
	at := pad2.Child("at")
	if at.NumChildren() >= 4 {
		t.Errorf("pad 2 (at ...) gained a 3rd argument for a zero angle: %s", SerializeNode(at))
	}
}

func TestFlipSilkAndCourtyardGeometry(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}

	line := fp.Child("fp_line")
	if start := line.Child("start"); AtomValue(start.ChildAt(2)) != "1" {
		t.Errorf("fp_line start.y = %q, want 1 (negated from -1)", AtomValue(start.ChildAt(2)))
	}
	if l := line.Child("layer"); AtomValue(l.ChildAt(1)) != "B.SilkS" {
		t.Errorf("fp_line layer = %q, want B.SilkS", AtomValue(l.ChildAt(1)))
	}

	circle := fp.Child("fp_circle")
	if center := circle.Child("center"); AtomValue(center.ChildAt(2)) != "0" {
		t.Errorf("fp_circle center.y = %q, want 0", AtomValue(center.ChildAt(2)))
	}

	poly := fp.Child("fp_poly")
	// ChildAt(0) is the "pts" head atom, not a point, so the 3rd point is
	// ChildAt(3).
	third := poly.Child("pts").ChildAt(3)
	if AtomValue(third.ChildAt(2)) != "-1" {
		t.Errorf("fp_poly 3rd point y = %q, want -1 (negated from 1)", AtomValue(third.ChildAt(2)))
	}
	if l := poly.Child("layer"); AtomValue(l.ChildAt(1)) != "B.CrtYd" {
		t.Errorf("fp_poly layer = %q, want B.CrtYd", AtomValue(l.ChildAt(1)))
	}
}

func TestFlipTextUsesOneEightyMinusAngleConvention(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}

	var refProp Node
	for c := range fp.Children() {
		if c.Kind() == KindList && c.Head() == "property" && AtomValue(c.ChildAt(1)) == "Reference" {
			refProp = c
		}
	}
	_, y, angle, err := AtPosition(refProp)
	if err != nil {
		t.Fatal(err)
	}
	if y != 1.5 {
		t.Errorf("Reference y = %v, want 1.5 (negated from -1.5)", y)
	}
	if angle != 165 { // 180 - 15
		t.Errorf("Reference angle = %v, want 165 (180 - 15)", angle)
	}
	if l := refProp.Child("layer"); AtomValue(l.ChildAt(1)) != "B.SilkS" {
		t.Errorf("Reference layer = %q, want B.SilkS", AtomValue(l.ChildAt(1)))
	}
}

func TestFlipUndoRestoresByteExactly(t *testing.T) {
	doc, fp := mustParseFlipBoard(t)
	before := Serialize(doc)

	edits, err := Flip(fp)
	if err != nil {
		t.Fatal(err)
	}
	afterFlip := Serialize(doc)
	if afterFlip == before {
		t.Fatal("Flip made no observable change")
	}

	redo := RestoreFlipEdits(edits)
	afterUndo := Serialize(doc)
	if afterUndo != before {
		t.Errorf("undo did not restore byte-exact original:\nbefore: %q\nafter:  %q", before, afterUndo)
	}

	RestoreFlipEdits(redo)
	afterRedo := Serialize(doc)
	if afterRedo != afterFlip {
		t.Errorf("redo did not restore byte-exact flipped state:\nwant: %q\ngot:  %q", afterFlip, afterRedo)
	}
}

func TestFlipTwiceReturnsToOriginalNumbers(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}
	x, y, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if x != 10 || y != 20 || angle != 30 {
		t.Errorf("double flip = (%v, %v, %v), want original (10, 20, 30)", x, y, angle)
	}
	if l := fp.Child("layer"); AtomValue(l.ChildAt(1)) != "F.Cu" {
		t.Errorf("layer after double flip = %q, want F.Cu", AtomValue(l.ChildAt(1)))
	}
}

// TestFlipRealCorpusFootprintsDoesNotError exercises Flip against every
// real footprint in the corpus: no panic, no error, and the only thing
// that changed is the flipped footprint's own subtree (a T-2-style check,
// since Flip is a much larger mutation than MOVE/ROTATE's single (at ...)
// node).
func TestFlipRealCorpusFootprintsDoesNotError(t *testing.T) {
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("../../testdata/boards", name)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Skipf("corpus file not present: %v", err)
			}
			doc, err := ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatal(err)
			}
			idx := BuildIndex(doc.Root())

			tested := 0
			for uuid, fp := range idx {
				before := Serialize(doc)
				edits, err := Flip(fp)
				if err != nil {
					t.Fatalf("Flip(%s): %v", uuid, err)
				}
				RestoreFlipEdits(edits)
				after := Serialize(doc)
				if after != before {
					t.Fatalf("Flip+undo on %s did not round-trip byte-exactly", uuid)
				}
				tested++
				if tested >= 20 {
					break // representative sample; the whole corpus would be slow
				}
			}
			if tested == 0 {
				t.Fatal("no footprints found to test")
			}
		})
	}
}

// serializeNode renders n's own subtree exactly as it would appear inline
// in the full document: writeNode uses each node's own stored Leading/
// Trailing text rather than depth-computed indentation (node.go's doc
// comment), so a node's isolated serialization is byte-identical to its
// span within the whole document -- no offset bookkeeping needed to compare
// "this one node, before vs after" from the outside.
func serializeNode(n Node) string {
	var b strings.Builder
	writeNode(&b, n)
	return b.String()
}

// TestFlipDiffScopedToFootprintSubtree is flip's own T-2-style structural-
// diff check (see internal/session/corpus_test.go's TestT2MutationDiffScoping
// for MOVE/ROTATE's version, which scans for a per-line "(at ...)"
// allowlist). Flip's legitimate change set is much larger -- the
// footprint's own (at)/(layer), every pad's (at)/(layers), every silk/
// courtyard graphic's points, and every text's (at)/(layer) -- too broad
// for a line-pattern allowlist, so this instead checks node-by-node that
// every OTHER top-level sibling in the real corpus board (every other
// footprint, (net ...), (gr_line ...), (zone ...), etc.) is byte-identical
// before and after, and only the target footprint's own subtree changed at
// all. What legitimately changes *inside* that subtree is already pinned
// down by the other Flip tests above.
func TestFlipDiffScopedToFootprintSubtree(t *testing.T) {
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("../../testdata/boards", name)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Skipf("corpus file not present: %v", err)
			}
			doc, err := ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatal(err)
			}
			idx := BuildIndex(doc.Root())

			tested := 0
			for targetUUID, fp := range idx {
				before := make([]string, doc.Root().NumChildren())
				for i, c := range doc.Root().ChildrenIdx() {
					before[i] = serializeNode(c)
				}

				edits, err := Flip(fp)
				if err != nil {
					t.Fatalf("Flip(%s): %v", targetUUID, err)
				}

				for i, c := range doc.Root().ChildrenIdx() {
					after := serializeNode(c)
					if c == fp {
						if after == before[i] {
							t.Errorf("Flip(%s) made no observable change to its own subtree", targetUUID)
						}
						continue
					}
					if after != before[i] {
						t.Errorf("Flip(%s) changed an unrelated top-level node (index %d, head %q):\nbefore: %q\nafter:  %q",
							targetUUID, i, c.Head(), before[i], after)
					}
				}

				RestoreFlipEdits(edits) // leave doc clean for the next uuid this loop tries
				tested++
				if tested >= 20 {
					break // representative sample; the whole corpus would be slow
				}
			}
			if tested == 0 {
				t.Fatal("no footprints found to test")
			}
		})
	}
}

func TestFlipTogglesTextMirrorAndUndoRestoresBytes(t *testing.T) {
	doc, fp := mustParseFlipBoard(t)
	before := Serialize(doc)

	edits, err := Flip(fp)
	if err != nil {
		t.Fatal(err)
	}
	after := Serialize(doc)
	if got := strings.Count(after, "(justify mirror)"); got != 2 {
		t.Fatalf("flip F->B added %d (justify mirror), want 2 (Reference and Value)\n%s", got, after)
	}

	// Flipping back removes them again, leaving no empty (justify).
	if _, err := Flip(fp); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(Serialize(doc), "justify"); got != 0 {
		t.Errorf("flip back left %d justify mentions, want 0", got)
	}

	// Undo of the first flip, after the second, is not meaningful; undo a
	// fresh single flip instead and check the exact bytes.
	doc2, fp2 := mustParseFlipBoard(t)
	edits2, _ := Flip(fp2)
	_ = RestoreFlipEdits(edits2)
	if got := Serialize(doc2); got != before {
		t.Errorf("undo did not restore the original bytes:\n%s", got)
	}
	_ = edits
}

func TestFlipRemovesExistingMirrorFromBackText(t *testing.T) {
	const src = `(kicad_pcb
  (footprint "Test:Part" (layer "B.Cu")
    (uuid "11111111-1111-1111-1111-111111111111")
    (at 10 20 180)
    (fp_text reference "R1" (at 0 -1.5 180) (layer "B.SilkS")
      (effects (font (size 1 1) (thickness 0.15)) (justify left mirror)))
  )
)`
	doc, err := ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	fp := BuildIndex(doc.Root())["11111111-1111-1111-1111-111111111111"]
	edits, err := Flip(fp)
	if err != nil {
		t.Fatal(err)
	}
	if out := Serialize(doc); strings.Contains(out, "mirror") || !strings.Contains(out, "(justify left)") {
		t.Errorf("expected (justify left) with mirror dropped, got:\n%s", out)
	}
	_ = RestoreFlipEdits(edits)
	if got := Serialize(doc); got != src {
		t.Errorf("undo did not restore the original bytes:\n%s", got)
	}
}
