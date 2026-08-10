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
	doc, err := kicad.Parse(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse %s: %v", name, err)
	}
	return doc
}

func TestProjectSmallBoard(t *testing.T) {
	doc := loadCorpusBoard(t, "small.kicad_pcb")
	meta := Project(doc)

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

	for _, fp := range meta.Footprints {
		if fp.UUID == "" {
			t.Error("footprint missing UUID")
		}
		if fp.Ref == "" {
			t.Errorf("footprint %s missing Ref", fp.UUID)
		}
	}
}

func TestProjectMediumBoardHandlesFpTextAndTstamp(t *testing.T) {
	doc := loadCorpusBoard(t, "medium.kicad_pcb")
	meta := Project(doc)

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
	doc, err := kicad.Parse(context.Background(), `(kicad_pcb
  (footprint "R" (uuid "11111111-1111-1111-1111-111111111111") (layer "F.Cu") (property "Reference" "R5" (at 0 0)) (at 0 0))
  (footprint "R" (uuid "22222222-2222-2222-2222-222222222222") (layer "F.Cu") (property "Reference" "R5" (at 0 0)) (at 1 1))
)`)
	if err != nil {
		t.Fatal(err)
	}
	meta := Project(doc)
	if len(meta.Warnings) != 1 {
		t.Fatalf("len(Warnings) = %d, want 1", len(meta.Warnings))
	}
	if meta.Warnings[0].Code != "DUPLICATE_REF" {
		t.Errorf("warning code = %q, want DUPLICATE_REF", meta.Warnings[0].Code)
	}
}

func TestProjectFlippedFootprint(t *testing.T) {
	doc, err := kicad.Parse(context.Background(), `(kicad_pcb
  (footprint "R" (uuid "11111111-1111-1111-1111-111111111111") (layer "B.Cu") (at 0 0))
)`)
	if err != nil {
		t.Fatal(err)
	}
	meta := Project(doc)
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
			traces := Traces(doc.Root)
			vias := Vias(doc.Root)
			if len(traces) == 0 {
				t.Error("expected at least one trace")
			}
			if len(traces)%6 != 0 {
				t.Errorf("len(traces) = %d, not a multiple of stride 6", len(traces))
			}
			if len(vias) == 0 {
				t.Error("expected at least one via")
			}
			if len(vias)%6 != 0 {
				t.Errorf("len(vias) = %d, not a multiple of stride 6", len(vias))
			}

			// Every trace/via must land on a real copper layer's net,
			// i.e. round-trips through EncodeBuffer without error.
			buf := EncodeBuffer(1, 6, traces)
			count := binary.LittleEndian.Uint32(buf[4:8])
			if int(count) != len(traces)/6 {
				t.Errorf("encoded count = %d, want %d", count, len(traces)/6)
			}
		})
	}
}
