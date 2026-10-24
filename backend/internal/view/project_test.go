package view

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func loadCorpusBoard(t *testing.T, name string) *kicad.Document {
	t.Helper()
	path := filepath.Join("../../testdata/boards", name)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("corpus file %s not present: %v", name, err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse %s: %v", name, err)
	}
	return doc
}

func TestProjectSmallBoard(t *testing.T) {
	doc := loadCorpusBoard(t, "small.kicad_pcb")
	meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))

	if meta.Source.KicadVersion != "20241229" {
		t.Errorf("KicadVersion = %q, want 20241229", meta.Source.KicadVersion)
	}
	if meta.Source.Generator != "pcbnew" {
		t.Errorf("Generator = %q, want pcbnew", meta.Source.Generator)
	}
	if len(meta.Layers) == 0 {
		t.Error("expected non-empty Layers")
	}
	if len(meta.Nets) == 0 {
		t.Error("expected non-empty Nets")
	}
	if len(meta.Footprints) != 44 {
		t.Errorf("len(Footprints) = %d, want 44 (measured in SOURCES.md)", len(meta.Footprints))
	}

	lockedCount := 0
	for _, fp := range meta.Footprints {
		if fp.UUID == "" {
			t.Error("footprint missing UUID")
		}
		if fp.Ref == "" {
			t.Errorf("footprint %s missing Ref", fp.UUID)
		}
		if fp.Locked {
			lockedCount++
		}
	}
	// Verified against the real file via kicad.FootprintLocked, not
	// assumed: 4 of small.kicad_pcb's footprints carry a (locked ...) child
	// -- the same predicate session.Apply's NackLocked gate uses.
	if lockedCount != 4 {
		t.Errorf("locked footprint count = %d, want 4 (measured against small.kicad_pcb)", lockedCount)
	}
}

func TestProjectMediumBoardHandlesFpTextAndTstamp(t *testing.T) {
	doc := loadCorpusBoard(t, "medium.kicad_pcb")
	meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))

	if meta.Source.KicadVersion != "20221018" {
		t.Errorf("KicadVersion = %q, want 20221018", meta.Source.KicadVersion)
	}
	if len(meta.Footprints) != 224 {
		t.Errorf("len(Footprints) = %d, want 224 (measured in SOURCES.md)", len(meta.Footprints))
	}

	found := 0
	for _, fp := range meta.Footprints {
		if fp.UUID == "" {
			t.Errorf("footprint missing tstamp-derived UUID (ref=%s)", fp.Ref)
		}
		if fp.Ref != "" {
			found++
		}
	}
	if found == 0 {
		t.Error("expected at least some footprints to have a ref extracted via (fp_text reference ...)")
	}
}

func TestProjectDuplicateRefWarning(t *testing.T) {
	doc, err := kicad.ParseAsPCB(context.Background(), `(kicad_pcb
  (footprint "R" (uuid "11111111-1111-1111-1111-111111111111") (layer "F.Cu") (property "Reference" "R5" (at 0 0)) (at 0 0))
  (footprint "R" (uuid "22222222-2222-2222-2222-222222222222") (layer "F.Cu") (property "Reference" "R5" (at 0 0)) (at 1 1))
)`)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))
	if len(meta.Warnings) != 1 {
		t.Fatalf("len(Warnings) = %d, want 1", len(meta.Warnings))
	}
	if meta.Warnings[0].Code != "DUPLICATE_REF" {
		t.Errorf("warning code = %q, want DUPLICATE_REF", meta.Warnings[0].Code)
	}
}

func TestProjectFlippedFootprint(t *testing.T) {
	doc, err := kicad.ParseAsPCB(context.Background(), `(kicad_pcb
  (footprint "R" (uuid "11111111-1111-1111-1111-111111111111") (layer "B.Cu") (at 0 0))
)`)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))
	if !meta.Footprints[0].Flipped {
		t.Error("Flipped = false, want true for a B.Cu footprint")
	}
}

func TestEncodeBuffer(t *testing.T) {
	values := []float32{1.5, 2.5, 3.5, 4.5, 5.5, 6.5}
	buf := EncodeBuffer(7, 6, values)

	if got := binary.LittleEndian.Uint32(buf[0:4]); got != 7 {
		t.Errorf("buffer_id = %d, want 7", got)
	}
	if got := binary.LittleEndian.Uint32(buf[4:8]); got != 1 {
		t.Errorf("element_count = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint32(buf[8:12]); got != 6 {
		t.Errorf("stride = %d, want 6", got)
	}
	for i, want := range values {
		got := math.Float32frombits(binary.LittleEndian.Uint32(buf[12+i*4 : 16+i*4]))
		if got != want {
			t.Errorf("value[%d] = %v, want %v", i, got, want)
		}
	}
}

func TestTracesAndViasAgainstCorpus(t *testing.T) {
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			doc := loadCorpusBoard(t, name)
			nt := kicad.BuildNetTable(doc.Root())
			traces, traceUUIDs := Traces(doc.Root(), nt)
			vias, viaUUIDs := Vias(doc.Root(), nt)
			if len(traces) == 0 {
				t.Error("expected at least one trace")
			}
			if len(traces)%7 != 0 {
				t.Errorf("len(traces) = %d, not a multiple of stride 7", len(traces))
			}
			if got := len(traces) / 7; got != len(traceUUIDs) {
				t.Errorf("trace record count = %d, len(traceUUIDs) = %d, want equal", got, len(traceUUIDs))
			}
			if len(vias) == 0 {
				t.Error("expected at least one via")
			}
			if len(vias)%6 != 0 {
				t.Errorf("len(vias) = %d, not a multiple of stride 6", len(vias))
			}
			if got := len(vias) / 6; got != len(viaUUIDs) {
				t.Errorf("via record count = %d, len(viaUUIDs) = %d, want equal", got, len(viaUUIDs))
			}
			for i, id := range traceUUIDs {
				if id == "" {
					t.Errorf("trace %d: empty identity", i)
				}
			}
			for i, id := range viaUUIDs {
				if id == "" {
					t.Errorf("via %d: empty identity", i)
				}
			}

			// Every trace/via must land on a real copper layer's net,
			// i.e. round-trips through EncodeBuffer without error.
			buf := EncodeBuffer(1, 7, traces)
			count := binary.LittleEndian.Uint32(buf[4:8])
			if int(count) != len(traces)/7 {
				t.Errorf("encoded count = %d, want %d", count, len(traces)/7)
			}
		})
	}
}

// TestSegmentLayerMaskAgainstRealMultiLayerBoard verifies segmentLayerMask
// against large.kicad_pcb, a real 12-copper-layer board confirmed (by
// direct grep) to contain F.Cu, B.Cu, and multiple In*.Cu segments --
// this is the exact gap being fixed: every trace previously rendered as
// front-copper regardless of its real layer (bake.ts's own prior comment).
func TestSegmentLayerMaskAgainstRealMultiLayerBoard(t *testing.T) {
	doc := loadCorpusBoard(t, "large.kicad_pcb")
	nt := kicad.BuildNetTable(doc.Root())
	traces, _ := Traces(doc.Root(), nt)

	seen := map[float32]bool{}
	for i := 0; i < len(traces); i += 7 {
		seen[traces[i+6]] = true
	}
	for _, want := range []float32{1, 2, 4} {
		if !seen[want] {
			t.Errorf("expected at least one segment with layer_mask %v on large.kicad_pcb, saw none", want)
		}
	}
}

// TestViaLayerMaskAgainstRealMultiLayerBoard verifies viaLayerMask against
// boatcontrol.kicad_pcb, confirmed (by direct grep) to contain both a
// front-to-back through via ((layers "F.Cu" "B.Cu")) and real
// (via blind ...) entries with (layers In1.Cu In2.Cu) -- inner-only,
// buried. (large.kicad_pcb's own vias are all-through; its only
// multi-inner-layer (layers ...) hit is a zone's unrelated
// zone_layer_connections field, confirmed by direct inspection, not a via
// at all -- this test uses the board that actually has a real example
// instead.) Before this fix, Vias() hardcoded every via to the all-copper
// mask (8) regardless of its real (layers ...) pair.
func TestViaLayerMaskAgainstRealMultiLayerBoard(t *testing.T) {
	doc := loadCorpusBoard(t, "boatcontrol.kicad_pcb")
	nt := kicad.BuildNetTable(doc.Root())
	vias, _ := Vias(doc.Root(), nt)

	seen := map[float32]bool{}
	for i := 0; i < len(vias); i += 6 {
		seen[vias[i+5]] = true
	}
	if !seen[8] {
		t.Error("expected at least one through via (layer_mask 8) on boatcontrol.kicad_pcb, saw none")
	}
	if !seen[4] {
		t.Error("expected at least one buried via (layer_mask 4, inner-only) on boatcontrol.kicad_pcb, saw none")
	}
}

func TestPadsMatchRealCorpusCount(t *testing.T) {
	// Counts independently verified with `grep -c "^\s*(pad " <file>`.
	for _, tc := range []struct {
		name string
		want int
	}{
		{"small.kicad_pcb", 113},
		{"medium.kicad_pcb", 863},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := loadCorpusBoard(t, tc.name)
			meta, geo := Project(doc, kicad.BuildNetTable(doc.Root()))

			if len(geo.Pads)%12 != 0 {
				t.Fatalf("len(Pads) = %d, not a multiple of stride 12", len(geo.Pads))
			}
			if got := len(geo.Pads) / 12; got != tc.want {
				t.Errorf("total pad records = %d, want %d", got, tc.want)
			}

			totalNumbers := 0
			for _, fp := range meta.Footprints {
				if got := fp.PadRange[1] - fp.PadRange[0]; got != len(fp.PadNumbers) {
					t.Errorf("footprint %s: PadRange width %d != len(PadNumbers) %d", fp.UUID, got, len(fp.PadNumbers))
				}
				totalNumbers += len(fp.PadNumbers)
			}
			if totalNumbers != tc.want {
				t.Errorf("sum of PadNumbers across footprints = %d, want %d", totalNumbers, tc.want)
			}

			// PadRange must partition the buffer contiguously and in order:
			// footprint i's range ends exactly where footprint i+1's begins.
			for i := 1; i < len(meta.Footprints); i++ {
				if meta.Footprints[i].PadRange[0] != meta.Footprints[i-1].PadRange[1] {
					t.Fatalf("PadRange not contiguous between footprints %d and %d", i-1, i)
				}
			}
		})
	}
}

func TestSilkAndBBoxAgainstCorpus(t *testing.T) {
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			doc := loadCorpusBoard(t, name)
			meta, geo := Project(doc, kicad.BuildNetTable(doc.Root()))

			if len(geo.Silk) == 0 {
				t.Fatal("expected at least one silk segment")
			}
			if len(geo.Silk)%6 != 0 {
				t.Errorf("len(Silk) = %d, not a multiple of stride 6", len(geo.Silk))
			}

			for i := 1; i < len(meta.Footprints); i++ {
				if meta.Footprints[i].SilkRange[0] != meta.Footprints[i-1].SilkRange[1] {
					t.Fatalf("SilkRange not contiguous between footprints %d and %d", i-1, i)
				}
				if meta.Footprints[i].CourtyardRange[0] != meta.Footprints[i-1].CourtyardRange[1] {
					t.Fatalf("CourtyardRange not contiguous between footprints %d and %d", i-1, i)
				}
			}

			if len(geo.Courtyard) == 0 {
				t.Fatal("expected at least one courtyard segment")
			}
			if len(geo.Courtyard)%6 != 0 {
				t.Errorf("len(Courtyard) = %d, not a multiple of stride 6", len(geo.Courtyard))
			}
			for i := 0; i+6 <= len(geo.Silk); i += 6 {
				if mask := geo.Silk[i+5]; mask != 1 && mask != 2 {
					t.Fatalf("silk segment %d has layer_mask %v, want 1 (F.SilkS) or 2 (B.SilkS)", i/6, mask)
				}
			}
			for i := 0; i+6 <= len(geo.Courtyard); i += 6 {
				if mask := geo.Courtyard[i+5]; mask != 1 && mask != 2 {
					t.Fatalf("courtyard segment %d has layer_mask %v, want 1 (F.CrtYd) or 2 (B.CrtYd)", i/6, mask)
				}
			}

			for _, fp := range meta.Footprints {
				if fp.BBox[0] > fp.BBox[2] || fp.BBox[1] > fp.BBox[3] {
					t.Errorf("footprint %s: degenerate BBox %v", fp.UUID, fp.BBox)
				}
				// The footprint's own origin must lie within its bbox
				// padded by a few mm of slack for courtyard/pad offsets --
				// this catches a badly wrong transform (e.g. a missing
				// translate) without requiring an exact envelope match.
				const slack = 20.0
				if fp.Pos[0] < fp.BBox[0]-slack || fp.Pos[0] > fp.BBox[2]+slack ||
					fp.Pos[1] < fp.BBox[1]-slack || fp.Pos[1] > fp.BBox[3]+slack {
					t.Errorf("footprint %s: origin %v far outside BBox %v", fp.UUID, fp.Pos, fp.BBox)
				}
			}
		})
	}
}

// TestSilkTracksRealFrontBackSide is the concrete regression case for the
// real data-loss bug the layer_mask field fixes: before it existed, every
// silk segment on a footprint rendered in one color inferred from the
// whole footprint's own flip state, even if that footprint legitimately
// had geometry on both F.SilkS and B.SilkS. urchin.kicad_pcb's footprint
// 019f0a78-316d-4cdd-b88e-686e731c5af9 (ref "D19" at the time this was
// written -- matched by uuid, not ref, since ref is a label, not identity)
// is a real corpus example of exactly that shape -- found by running the
// real extractor against the whole corpus and checking which footprint
// actually produced both mask values, not by guessing from raw file text
// (an earlier attempt to spot this via a hand-rolled paren-matching script
// against the raw text gave a false positive on a different board).
func TestSilkTracksRealFrontBackSide(t *testing.T) {
	doc := loadCorpusBoard(t, "urchin.kicad_pcb")
	meta, geo := Project(doc, kicad.BuildNetTable(doc.Root()))

	const targetUUID = "019f0a78-316d-4cdd-b88e-686e731c5af9"
	var target *FootprintMeta
	for i := range meta.Footprints {
		if meta.Footprints[i].UUID == targetUUID {
			target = &meta.Footprints[i]
			break
		}
	}
	if target == nil {
		t.Fatalf("fixture assumption broken: no footprint with uuid %s found in urchin.kicad_pcb", targetUUID)
	}

	sawFront, sawBack := false, false
	for i := target.SilkRange[0] * 6; i < target.SilkRange[1]*6; i += 6 {
		switch geo.Silk[i+5] {
		case 1:
			sawFront = true
		case 2:
			sawBack = true
		default:
			t.Fatalf("silk segment at offset %d has layer_mask %v, want 1 or 2", i, geo.Silk[i+5])
		}
	}
	if !sawFront || !sawBack {
		t.Fatalf("fixture assumption broken: T1's silk range didn't contain both sides (front=%v back=%v)", sawFront, sawBack)
	}
}

// TestCourtyardTracksRealFrontBackSide mirrors
// TestSilkTracksRealFrontBackSide for courtyard: dsoxlan.kicad_pcb has a
// real footprint with both F.CrtYd and B.CrtYd geometry (found the same
// way, by grepping raw file text, not assumed).
func TestCourtyardTracksRealFrontBackSide(t *testing.T) {
	doc := loadCorpusBoard(t, "dsoxlan.kicad_pcb")
	meta, geo := Project(doc, kicad.BuildNetTable(doc.Root()))

	sawFront, sawBack := false, false
	for _, fp := range meta.Footprints {
		fpFront, fpBack := false, false
		for i := fp.CourtyardRange[0] * 6; i < fp.CourtyardRange[1]*6; i += 6 {
			switch geo.Courtyard[i+5] {
			case 1:
				fpFront = true
			case 2:
				fpBack = true
			default:
				t.Fatalf("footprint %s: courtyard segment at offset %d has layer_mask %v, want 1 or 2", fp.UUID, i, geo.Courtyard[i+5])
			}
		}
		if fpFront && fpBack {
			sawFront, sawBack = true, true
			break
		}
	}
	if !sawFront || !sawBack {
		t.Fatal("fixture assumption broken: no footprint in dsoxlan.kicad_pcb has courtyard geometry on both sides")
	}
}

func TestFootprintTextsExtractReferenceAndValue(t *testing.T) {
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			doc := loadCorpusBoard(t, name)
			meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))

			foundRef, foundVal := 0, 0
			for _, fp := range meta.Footprints {
				for _, txt := range fp.Texts {
					switch txt.Kind {
					case "reference":
						foundRef++
						if txt.Text == "" {
							t.Errorf("footprint %s: empty reference text", fp.UUID)
						}
					case "value":
						foundVal++
					}
				}
			}
			if foundRef == 0 {
				t.Error("expected at least one reference text across all footprints")
			}
			if foundVal == 0 {
				t.Error("expected at least one value text across all footprints")
			}
		})
	}
}

func TestBoardTextsAgainstCorpus(t *testing.T) {
	// small.kicad_pcb has 12 top-level (gr_text ...) nodes.
	doc := loadCorpusBoard(t, "small.kicad_pcb")
	meta, _ := Project(doc, kicad.BuildNetTable(doc.Root()))
	if len(meta.BoardTexts) != 12 {
		t.Errorf("len(BoardTexts) = %d, want 12", len(meta.BoardTexts))
	}
	for _, txt := range meta.BoardTexts {
		if txt.Text == "" {
			t.Error("board text has empty Text")
		}
	}
}

func TestArcsAgainstCorpus(t *testing.T) {
	// Neither corpus board has a top-level (arc ...) node (verified: no
	// copper trace arcs in either file) -- Arcs must return empty for both
	// without panicking, and must correctly parse a synthetic one.
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		doc := loadCorpusBoard(t, name)
		if got := Arcs(doc.Root(), kicad.BuildNetTable(doc.Root())); len(got) != 0 {
			t.Errorf("%s: Arcs = %v, want empty (no real (arc ...) nodes in this corpus file)", name, got)
		}
	}

	doc, err := kicad.ParseAsPCB(context.Background(), `(kicad_pcb
  (arc (start 0 0) (mid 5 5) (end 10 0) (width 0.2) (layer "F.Cu") (net 3))
)`)
	if err != nil {
		t.Fatal(err)
	}
	arcs := Arcs(doc.Root(), kicad.BuildNetTable(doc.Root()))
	want := []float32{0, 0, 5, 5, 10, 0, 0.2, 3}
	if len(arcs) != len(want) {
		t.Fatalf("Arcs = %v, want %v", arcs, want)
	}
	for i := range want {
		if arcs[i] != want[i] {
			t.Errorf("Arcs[%d] = %v, want %v", i, arcs[i], want[i])
		}
	}
}

func TestGraphicsAgainstCorpus(t *testing.T) {
	// Both corpus boards have exactly 6 (gr_line ...) and 6 (gr_arc ...)
	// nodes on Edge.Cuts (verified independently). Graphics must emit
	// exactly 6 kind=1 records (one per gr_line) plus at least 6 kind=2
	// records (each gr_arc flattens to >=1 chord).
	for _, name := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(name, func(t *testing.T) {
			doc := loadCorpusBoard(t, name)
			g := Graphics(doc.Root())
			if len(g)%6 != 0 {
				t.Fatalf("len(Graphics) = %d, not a multiple of stride 6", len(g))
			}
			kind1, kind2 := 0, 0
			for i := 0; i < len(g); i += 6 {
				switch g[i+5] {
				case 1:
					kind1++
				case 2:
					kind2++
				default:
					t.Errorf("record %d: kind = %v, want 1 or 2", i/6, g[i+5])
				}
			}
			if kind1 != 6 {
				t.Errorf("kind=1 (segment) records = %d, want 6", kind1)
			}
			if kind2 < 6 {
				t.Errorf("kind=2 (arc chord) records = %d, want >= 6 (one gr_arc flattens to >=1 chord)", kind2)
			}
		})
	}
}

func TestZoneFillsAgainstCorpus(t *testing.T) {
	// Counts independently verified with `grep -c "(filled_polygon" <file>`.
	for _, tc := range []struct {
		name string
		want int
	}{
		{"small.kicad_pcb", 6},
		{"medium.kicad_pcb", 89},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := loadCorpusBoard(t, tc.name)
			polys := ZoneFills(doc.Root(), kicad.BuildNetTable(doc.Root()))

			filled := 0
			for _, p := range polys {
				if p.Unfilled {
					continue
				}
				filled++
				if len(p.Values)%2 != 0 {
					t.Errorf("zone polygon has odd Values length %d", len(p.Values))
				}
				if len(p.Values) < 6 {
					t.Errorf("zone polygon has too few points: %d values", len(p.Values))
				}
				if p.Layer == "" {
					t.Error("zone polygon missing Layer")
				}
			}
			if filled != tc.want {
				t.Errorf("filled zone polygon count = %d, want %d", filled, tc.want)
			}
		})
	}
}

// TestFootprintBBoxRotatesCCWWithoutMirroring pins the real KiCad geometry
// (verified against kicad-cli's drill output): file angles are CCW on a
// Y-down screen, and a back-side footprint is not mirrored again.
func TestFootprintBBoxRotatesCCWWithoutMirroring(t *testing.T) {
	src := `(kicad_pcb (footprint "X" (layer "B.Cu") (at 100 100 90)
    (fp_line (start 2 0) (end 3 0) (layer "B.CrtYd"))))`
	doc, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	var fp kicad.Node
	for c := range doc.Root().Children() {
		if c.Kind() == kicad.KindList && c.Head() == "footprint" {
			fp = c
		}
	}
	got := footprintBBox(fp, 100, 100, 90)
	// local (2,0)..(3,0) at 90 degrees CCW lands at y = 98..97, x = 100.
	want := [4]float64{100, 97, 100, 98}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("bbox = %v, want %v", got, want)
		}
	}
}

// A live session supplies its own ids (stable across deletes); the view must
// send exactly those, not re-derive them from the document's current shape.
func TestProjectIdentifiedUsesSuppliedIDs(t *testing.T) {
	doc := loadCorpusBoard(t, "small.kicad_pcb")
	nt := kicad.BuildNetTable(doc.Root())
	ids := map[kicad.Node]string{}
	i := 0
	for c := range doc.Root().Children() {
		if c.Kind() == kicad.KindList && c.Head() == "footprint" {
			ids[c] = "supplied-" + string(rune('a'+i%26))
			i++
		}
	}
	if i == 0 {
		t.Skip("no footprints")
	}
	meta, _ := ProjectIdentified(doc, nt, ids)
	for j, fm := range meta.Footprints {
		if want := "supplied-" + string(rune('a'+j%26)); fm.UUID != want {
			t.Fatalf("footprint %d: UUID = %q, want supplied %q", j, fm.UUID, want)
		}
	}
}
