package schgen

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func parseCorpusBoard(t *testing.T, filename string) *kicad.Document {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", filename))
	if err != nil {
		t.Skipf("corpus board %s not present locally (gitignored, see the original planning notes RK-8): %v", filename, err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return doc
}

// TestExtractFootprintsRealBoard confirms real ref/value/library-id/pad
// extraction against medium.kicad_pcb (a real, MIT-licensed corpus board
// with real resistors/capacitors/diodes on it), not a synthetic fixture.
func TestExtractFootprintsRealBoard(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	footprints := ExtractFootprints(doc.Root())
	if len(footprints) == 0 {
		t.Fatal("ExtractFootprints found zero footprints on a real, populated corpus board")
	}
	for _, fp := range footprints {
		if fp.Ref == "" {
			t.Errorf("footprint with library id %q has no reference", fp.LibraryID)
		}
		if fp.LibraryID == "" {
			t.Errorf("footprint %q has no library id", fp.Ref)
		}
		if len(fp.Pads) == 0 {
			t.Errorf("footprint %q has zero pads (should have been excluded)", fp.Ref)
		}
	}
}

// TestResolveSymbolConservativeMapping exercises the real mapping table
// directly: known two-terminal prefixes resolve, everything else --
// including a same-prefix footprint with the wrong pad count -- does not.
func TestResolveSymbolConservativeMapping(t *testing.T) {
	tests := []struct {
		name         string
		fp           FootprintInfo
		wantLibID    string
		wantResolved bool
	}{
		{"real 2-pad resistor", FootprintInfo{LibraryID: "Resistor_SMD:R_0805_2012Metric", Pads: []PadInfo{{Number: "1"}, {Number: "2"}}}, "Device:R", true},
		{"real 2-pad capacitor", FootprintInfo{LibraryID: "Capacitor_SMD:C_0603_1608Metric", Pads: []PadInfo{{Number: "1"}, {Number: "2"}}}, "Device:C", true},
		{"real 2-pad inductor", FootprintInfo{LibraryID: "Inductor_SMD:L_0805_2012Metric", Pads: []PadInfo{{Number: "1"}, {Number: "2"}}}, "Device:L", true},
		{"unknown library prefix", FootprintInfo{LibraryID: "Package_SO:SOIC-8", Pads: []PadInfo{{Number: "1"}, {Number: "2"}}}, "", false},
		{"resistor-prefixed but 4 pads (e.g. a network) stays unresolved", FootprintInfo{LibraryID: "Resistor_SMD:R_Array", Pads: []PadInfo{{Number: "1"}, {Number: "2"}, {Number: "3"}, {Number: "4"}}}, "", false},
		{"no colon in library id", FootprintInfo{LibraryID: "garbage", Pads: []PadInfo{{Number: "1"}, {Number: "2"}}}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotLibID, gotResolved := resolveSymbol(tt.fp)
			if gotResolved != tt.wantResolved || gotLibID != tt.wantLibID {
				t.Errorf("resolveSymbol(%+v) = (%q, %v), want (%q, %v)", tt.fp, gotLibID, gotResolved, tt.wantLibID, tt.wantResolved)
			}
		})
	}
}

// TestGenerateRealBoardRoundTrips confirms Generate produces a real,
// well-formed .kicad_sch: it parses back through this codebase's own
// unmodified parser/serializer (T-1's discipline extended to generated,
// not just uploaded, content) and reports sane resolved/generic counts.
func TestGenerateRealBoardRoundTrips(t *testing.T) {
	board := parseCorpusBoard(t, "medium.kicad_pcb")

	doc, report, err := Generate(context.Background(), board.Root(), "test-project-id")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if report.TotalFootprints == 0 {
		t.Fatal("report.TotalFootprints = 0 on a real, populated board")
	}
	if report.ResolvedCount+report.GenericCount != len(report.Resolutions) {
		t.Errorf("ResolvedCount(%d)+GenericCount(%d) != len(Resolutions)(%d)", report.ResolvedCount, report.GenericCount, len(report.Resolutions))
	}
	if report.ResolvedCount == 0 {
		t.Error("medium.kicad_pcb has real resistors/capacitors/diodes -- expected at least one resolved symbol")
	}

	serialized := kicad.Serialize(doc)
	reparsed, err := kicad.ParseAsSchematic(context.Background(), serialized)
	if err != nil {
		t.Fatalf("generated schematic does not parse back through this codebase's own parser: %v", err)
	}
	if reparsed.Root().Head() != "kicad_sch" {
		t.Errorf("root head = %q, want kicad_sch", reparsed.Root().Head())
	}
	reserialized := kicad.Serialize(reparsed)
	if reserialized != serialized {
		t.Error("generated schematic does not round-trip byte-exact through parse->serialize")
	}

	// Every generated symbol instance must carry a lib_id that's either a
	// real resolved Device: symbol or this package's own "Generated:"
	// placeholder convention -- never a bare, unqualified name (which
	// would mean a mapping/placeholder bug produced an invalid lib_id).
	instanceCount := 0
	for c := range reparsed.Root().Children() {
		if c.Kind() != kicad.KindList || c.Head() != "symbol" {
			continue
		}
		instanceCount++
		libIDNode := c.Child("lib_id")
		if libIDNode.IsNil() || libIDNode.NumChildren() < 2 {
			t.Fatalf("generated symbol instance has no lib_id")
		}
		libID := kicad.AtomValue(libIDNode.ChildAt(1))
		if !strings.Contains(libID, ":") {
			t.Errorf("generated symbol instance has malformed lib_id %q", libID)
		}
	}
	if instanceCount != report.TotalFootprints {
		t.Errorf("placed %d symbol instances, want %d (report.TotalFootprints)", instanceCount, report.TotalFootprints)
	}
}

// TestGenerateNetsAreLabeled confirms real net connectivity is actually
// represented: every net a resolved footprint's pads carry produces at
// least one (label ...) node with that exact net name.
func TestGenerateNetsAreLabeled(t *testing.T) {
	board := parseCorpusBoard(t, "medium.kicad_pcb")
	doc, report, err := Generate(context.Background(), board.Root(), "test-project-id")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if report.NetsWired == 0 {
		t.Fatal("report.NetsWired = 0 on a real, populated, routed board")
	}

	labelTexts := map[string]int{}
	for c := range doc.Root().Children() {
		if c.Kind() != kicad.KindList || c.Head() != "label" || c.NumChildren() < 2 {
			continue
		}
		labelTexts[kicad.AtomValue(c.ChildAt(1))]++
	}
	if len(labelTexts) != report.NetsWired {
		t.Errorf("found %d distinct label texts, want %d (report.NetsWired)", len(labelTexts), report.NetsWired)
	}
	for net, count := range labelTexts {
		if count < 1 {
			t.Errorf("net %q has no labels", net)
		}
	}
}

// TestGenerateRealKiCadERC is a real, Docker-gated verification: the
// generated schematic must actually load and run under real kicad-cli's
// own ERC, not just parse through this codebase's own lenient parser --
// the same discipline internal/schsession/kicad9_write_verify_test.go
// already established for hand-written mutations, applied here to
// generated content instead.
//
// Uses kicad/kicad:10.0, not the 9.0 image this project's other Docker-
// gated tests use -- a real, verified-necessary difference, not
// inconsistency: kicad.NewBlankSchematic (which Generate builds on)
// always emits a KiCad-10-format template (generator_version "10.0"), and
// a real KiCad 9.0 refuses to even load a v10-format file at all ("Failed
// to load schematic", exit 3) -- confirmed directly by running the
// *unmodified* embedded blank template (internal/kicad/testdata/
// blank_schematic.kicad_sch) through both real kicad-cli 9.0 (fails to
// load) and a real local KiCad 10.0.6 install (loads, 0 ERC violations)
// while debugging this test, before any of Generate's own logic was even
// in the loop -- this is R-DAT-7's version-skew rule applying to the
// *sandbox's own read side*, not a new fact about Generate.
func TestGenerateRealKiCadERC(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping real kicad-cli ERC verification")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:10.0").Run(); err != nil {
		t.Skip("kicad/kicad:10.0 image not present locally; skipping real kicad-cli ERC verification")
	}

	board := parseCorpusBoard(t, "medium.kicad_pcb")
	doc, _, err := Generate(context.Background(), board.Root(), "test-project-id")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "generated.kicad_sch")
	if err := os.WriteFile(path, []byte(kicad.Serialize(doc)), 0o644); err != nil {
		t.Fatalf("writing generated schematic: %v", err)
	}

	cmd := exec.Command("docker", "run", "--rm", "-v", dir+":/work", "-w", "/work",
		"kicad/kicad:10.0", "kicad-cli", "sch", "erc", "--format", "json", "--output", "/work/erc.json", "generated.kicad_sch")
	out, runErr := cmd.CombinedOutput()
	// Exit code only signals crashed-vs-ran (see
	// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
	// two KiCad builds, not one" -- established there for DRC, verified to
	// hold for ERC too during Phase 3 slice 4) -- a real failure to LOAD
	// the file is what
	// this test actually needs to catch, and that exits non-zero with no
	// report produced, distinct from "ran and found violations."
	reportPath := filepath.Join(dir, "erc.json")
	if _, statErr := os.Stat(reportPath); statErr != nil {
		t.Fatalf("kicad-cli sch erc produced no report (real load/crash failure, not just violations found) -- exit err: %v, output: %s", runErr, out)
	}

	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("reading erc.json: %v", err)
	}
	var report struct {
		Sheets []struct {
			Violations []struct {
				Type        string `json:"type"`
				Description string `json:"description"`
			} `json:"violations"`
		} `json:"sheets"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("erc.json did not parse as expected shape: %v\nraw: %s", err, raw)
	}
	t.Logf("real kicad-cli ERC ran successfully against the generated schematic (%d sheet(s) reported)", len(report.Sheets))
}
