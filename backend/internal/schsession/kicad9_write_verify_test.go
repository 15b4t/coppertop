package schsession

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// realKiCad9SchematicPath returns the real, user-supplied KiCad 9.0.9
// export this codebase's "20250114" allowlist entry (sch_versions.go) is
// verified against -- not committed to this repo (gitignored under tmp/,
// provenance/license undetermined), so this is only present on a machine
// that already has it. Real invocation, never assumed: callers must check
// the returned path is non-empty and skip otherwise, the same discipline
// kicad10CLIPath (internal/session's own copy) follows for its own
// optional real dependency.
func realKiCad9SchematicPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "tmp", "corpus", "schematics", "USB-C.kicad_sch")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return abs
}

// requireDockerKiCad9 mirrors cmd/server's own helper of the same name
// (drc_test.go) -- kept as a separate copy since neither package depends on
// the other and this is only a handful of lines.
func requireDockerKiCad9(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping KiCad 9 write-verify test")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally; skipping KiCad 9 write-verify test")
	}
}

// TestV9SchematicSymbolPlacementStillLoadsInRealKiCad9 is this codebase's
// own verification that authoring against a genuine KiCad-9-exported
// schematic (version "20250114", sch_versions.go's own newly-added entry)
// still produces a file real KiCad 9 accepts -- the same "verify with the
// real tool, don't trust code-reading" standard applied to the v10 entry's
// own kicad10_write_verify_test.go. Unlike that test (which uses `pcb/sch
// upgrade` as its load-validity check), this project's own kicad/kicad:9.0
// Docker image has no `sch upgrade` subcommand at all (confirmed via
// `kicad-cli sch --help`: only erc and export exist) -- `sch erc` is used
// instead: it must fully parse the mutated file to run any check at all, so
// a clean exit (regardless of how many real electrical violations it
// reports) means KiCad 9 itself accepted the file's shape.
func TestV9SchematicSymbolPlacementStillLoadsInRealKiCad9(t *testing.T) {
	path := realKiCad9SchematicPath(t)
	if path == "" {
		t.Skip("real KiCad 9 schematic not found at tmp/corpus/schematics/USB-C.kicad_sch -- see sch_versions.go's \"20250114\" entry for what this verifies")
	}
	requireDockerKiCad9(t)

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading USB-C.kicad_sch: %v", err)
	}
	s := newTestSession(t, string(src))

	id := kicad.NewUUID()
	if err := s.CreateSymbol(id, CreateSymbolParams{SymbolID: "Device:R", X: 50, Y: 50, Unit: 1}); err != nil {
		t.Fatalf("CreateSymbol: %v", err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "mutated_v9.kicad_sch")
	out := []byte(kicad.Serialize(s.Doc))
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		t.Fatalf("writing mutated file: %v", err)
	}

	// Docker mounts a directory, not a single file -- outDir is used
	// exactly as it is (a fresh t.TempDir(), containing only this one
	// file) so kicad-cli only ever sees the file this test wrote.
	cmd := exec.Command("docker", "run", "--rm",
		"-v", outDir+":/work",
		"kicad/kicad:9.0", "kicad-cli", "sch", "erc",
		"--format", "json", "--output", "/work/erc.json", "/work/mutated_v9.kicad_sch")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("real kicad-cli 9 rejected the mutated file (exit err %v):\n%s", err, output)
	}
	t.Logf("kicad-cli 9 sch erc output: %s", output)
}
