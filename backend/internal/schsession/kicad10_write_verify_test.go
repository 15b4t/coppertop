package schsession

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// kicad10CLIPath mirrors internal/session's own helper of the same name --
// see that copy's doc comment for what tmp/kicad10/ is and why it isn't on
// PATH. Kept as a separate copy rather than exported from internal/session,
// since neither package otherwise depends on the other and this is only a
// handful of lines.
func kicad10CLIPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "tmp", "kicad10", "squashfs-root", "usr", "bin", "kicad-cli")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return abs
}

// TestV10SchematicSymbolPlacementStillLoadsInRealKiCad10 verifies this
// codebase's schematic authoring writes (NewSymbolInstance's always-3-arg
// schAtNode, in particular -- internal/kicad/create_sch.go, fixed earlier
// in Phase 3 against a real KiCad 9 file) still produce a file real KiCad
// 10 accepts. Unlike the PCB side (see internal/session's own
// kicad10_write_verify_test.go), no schematic-side field this codebase
// writes changed shape in v10 (see testdata/schematics/SOURCES.md's
// Arduino_Uno_v10.kicad_sch entry) -- this test exists to confirm that
// claim by real invocation rather than leave it as an unverified assertion.
func TestV10SchematicSymbolPlacementStillLoadsInRealKiCad10(t *testing.T) {
	cli := kicad10CLIPath(t)
	if cli == "" {
		t.Skip("real KiCad 10 kicad-cli not found at tmp/kicad10/ -- see backend/testdata/schematics/SOURCES.md's Arduino_Uno_v10.kicad_sch entry for how to obtain it")
	}

	s := newRealCorpusSession(t, "Arduino_Uno_v10.kicad_sch")

	id := kicad.NewUUID()
	if err := s.CreateSymbol(id, CreateSymbolParams{SymbolID: "Device:R", X: 50, Y: 50, Unit: 1}); err != nil {
		t.Fatalf("CreateSymbol: %v", err)
	}

	out := []byte(kicad.Serialize(s.Doc))
	outPath := filepath.Join(t.TempDir(), "mutated_v10.kicad_sch")
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		t.Fatalf("writing mutated file: %v", err)
	}

	cmd := exec.Command(cli, "sch", "upgrade", "--force", outPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("real kicad-cli 10 rejected the mutated file (exit err %v):\n%s", err, output)
	}
	t.Logf("kicad-cli 10 sch upgrade output: %s", output)
}

// TestBlankSchematicThenSymbolPlacementLoadsInRealKiCad10 verifies the
// full "New blank schematic" -> author flow end to end: a schematic
// created from nothing (kicad.NewBlankSchematic, not an uploaded file)
// must accept a real placement through this same schsession machinery, and
// the result must still be a file real KiCad 10 accepts. This is the
// schematic-side counterpart to the "start from true scratch" gap the
// project flow review flagged (no blank-schematic path existed before
// this).
func TestBlankSchematicThenSymbolPlacementLoadsInRealKiCad10(t *testing.T) {
	cli := kicad10CLIPath(t)
	if cli == "" {
		t.Skip("real KiCad 10 kicad-cli not found at tmp/kicad10/ -- see backend/internal/kicad/testdata/SOURCES.md's blank_schematic.kicad_sch entry for how to obtain it")
	}

	doc, err := kicad.NewBlankSchematic(context.Background())
	if err != nil {
		t.Fatalf("NewBlankSchematic: %v", err)
	}
	s := New("sess-blank", "proj-blank", doc)

	id := kicad.NewUUID()
	if err := s.CreateSymbol(id, CreateSymbolParams{SymbolID: "Device:R", X: 50, Y: 50, Unit: 1}); err != nil {
		t.Fatalf("CreateSymbol against a blank schematic: %v", err)
	}
	if err := s.CreateWire(kicad.NewUUID(), CreateWireParams{StartX: 40, StartY: 50, EndX: 50, EndY: 50}); err != nil {
		t.Fatalf("CreateWire against a blank schematic: %v", err)
	}

	out := []byte(kicad.Serialize(s.Doc))
	outPath := filepath.Join(t.TempDir(), "blank_then_authored.kicad_sch")
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		t.Fatalf("writing authored file: %v", err)
	}

	cmd := exec.Command(cli, "sch", "erc", "--format", "json", "--output", filepath.Join(t.TempDir(), "erc.json"), outPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("real kicad-cli 10 rejected the authored blank-schematic file (exit err %v):\n%s", err, output)
	}
	t.Logf("kicad-cli 10 sch erc output: %s", output)
}
