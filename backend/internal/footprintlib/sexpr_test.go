package footprintlib

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// TestParseSExpr_RoundTripsRealSeedFiles is this package's version of
// internal/kicad's T-1 gate: parse -> serialize must be byte-identical for
// every real, checked-in .kicad_mod seed file, not just a couple of
// samples. This is the concrete verification that this package's small
// independent grammar implementation (sexpr.go) really does match
// internal/kicad's own grammar, rather than an assumption.
func TestParseSExpr_RoundTripsRealSeedFiles(t *testing.T) {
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
		root, trailing, err := parseSExpr(string(raw))
		if err != nil {
			t.Fatalf("parsing %s: %v", p, err)
		}
		got := kicad.Serialize(&kicad.Document{Root: root, Trailing: trailing})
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

// TestParseSExpr_HandlesBothQuotedAndBareAtomStyles verifies against two
// real, deliberately different files that this parser handles both
// observed real-world styles: a modern quoted-atom file (layer/name/attr
// values quoted) and an older bare-atom file (same fields unquoted) --
// both are genuinely present in the real kicad-footprints 7.0.11 package,
// not a hypothetical.
func TestParseSExpr_HandlesBothQuotedAndBareAtomStyles(t *testing.T) {
	quoted, err := fs.ReadFile(seedFS, "seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(quoted), `(footprint "R_0805_2012Metric"`) {
		t.Fatal("test fixture assumption changed: expected a quoted-name footprint")
	}
	root, _, err := parseSExpr(string(quoted))
	if err != nil {
		t.Fatalf("parsing quoted-style file: %v", err)
	}
	if kicad.AtomValue(root.Children[1]) != "R_0805_2012Metric" {
		t.Fatalf("unexpected name: %q", kicad.AtomValue(root.Children[1]))
	}

	bare, err := fs.ReadFile(seedFS, "seed/Package_SO.pretty/SOIC-8_3.9x4.9mm_P1.27mm.kicad_mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bare), `(footprint "SOIC`) {
		t.Fatal("test fixture assumption changed: expected a bare-name footprint")
	}
	root2, _, err := parseSExpr(string(bare))
	if err != nil {
		t.Fatalf("parsing bare-style file: %v", err)
	}
	if kicad.AtomValue(root2.Children[1]) != "SOIC-8_3.9x4.9mm_P1.27mm" {
		t.Fatalf("unexpected name: %q", kicad.AtomValue(root2.Children[1]))
	}
}
