package footprintlib

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// TestParseFootprintSource_RoundTripsRealSeedFiles is this package's version of
// internal/kicad's T-1 gate: parse -> serialize must be byte-identical for
// every real, checked-in .kicad_mod seed file, not just a couple of
// samples. It was written to verify this package's own former copy of the
// grammar; now that .kicad_mod files go through kicad.ParseAsFootprint, it
// verifies the shared implementation against the same real seed corpus -- the
// coverage is kept deliberately, not deleted with the copy it once tested.
func TestParseFootprintSource_RoundTripsRealSeedFiles(t *testing.T) {
	count := 0
	err := fs.WalkDir(seedFS, "seed", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".kicad_mod") {
			return nil
		}
		raw, err := fs.ReadFile(seedFS, p)
		if err != nil {
			t.Fatalf("reading %s: %v", p, err)
		}
		doc, err := parseFootprintSource(string(raw))
		if err != nil {
			t.Fatalf("parsing %s: %v", p, err)
		}
		got := kicad.Serialize(doc)
		if got != string(raw) {
			t.Fatalf("round-trip mismatch for %s:\n--- want ---\n%s\n--- got ---\n%s", p, raw, got)
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 900 {
		t.Fatalf("expected several hundred real seed files to round-trip, got %d", count)
	}
	t.Logf("round-tripped %d real .kicad_mod seed files byte-exact", count)
}

// TestParseFootprintSource_HandlesBothQuotedAndBareAtomStyles verifies against two
// real, deliberately different files that this parser handles both
// observed real-world styles: a modern quoted-atom file (layer/name/attr
// values quoted) and an older bare-atom file (same fields unquoted) --
// both are genuinely present in the real kicad-footprints 7.0.11 package,
// not a hypothetical.
func TestParseFootprintSource_HandlesBothQuotedAndBareAtomStyles(t *testing.T) {
	quoted, err := fs.ReadFile(seedFS, "seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(quoted), `(footprint "R_0805_2012Metric"`) {
		t.Fatal("test fixture assumption changed: expected a quoted-name footprint")
	}
	doc, err := parseFootprintSource(string(quoted))
	if err != nil {
		t.Fatalf("parsing quoted-style file: %v", err)
	}
	if kicad.AtomValue(doc.Root().ChildAt(1)) != "R_0805_2012Metric" {
		t.Fatalf("unexpected name: %q", kicad.AtomValue(doc.Root().ChildAt(1)))
	}

	bare, err := fs.ReadFile(seedFS, "seed/Package_SO.pretty/SOIC-8_3.9x4.9mm_P1.27mm.kicad_mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bare), `(footprint "SOIC`) {
		t.Fatal("test fixture assumption changed: expected a bare-name footprint")
	}
	doc2, err := parseFootprintSource(string(bare))
	if err != nil {
		t.Fatalf("parsing bare-style file: %v", err)
	}
	if kicad.AtomValue(doc2.Root().ChildAt(1)) != "SOIC-8_3.9x4.9mm_P1.27mm" {
		t.Fatalf("unexpected name: %q", kicad.AtomValue(doc2.Root().ChildAt(1)))
	}
}
