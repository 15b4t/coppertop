package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// kicad10CLIPath returns the real, locally installed KiCad 10 kicad-cli
// binary this session's own v10-compatibility work extracted to
// tmp/kicad10/ (see backend/testdata/boards/SOURCES.md's small_v10.kicad_pcb
// entry) -- not a system package, so not on PATH, and gitignored (tmp/ per
// the repo's own .gitignore), so this is only present on a machine that has
// gone through that extraction. Real invocation, never assumed: callers
// must check the returned path is non-empty and skip otherwise, the same
// discipline internal/batch's own dockerKiCad9Available() follows for its
// own optional real dependency.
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

// TestV10BoardMutationStillLoadsInRealKiCad10 is this session's own
// verification that the write-side fix in internal/kicad/net.go (net.go's
// doc comment) actually produces a file real KiCad 10 accepts, not just one
// this codebase's own lenient parser round-trips -- the same "verify with
// the real tool, don't trust code-reading" standard this project applies to
// every other file-format claim (e.g. the schematic (at ...) angle-argument
// bug and the instances/reference desync bug, both found this way during
// Phase 3). `pcb upgrade` is used as the load-validity check: it must
// successfully parse the file to re-save it, and re-saving an
// already-v10-format file is a no-op shape-wise, so a clean exit here means
// KiCad 10 itself accepted the (net "NAME")-shaped fields this test's
// CreateSegment/CreateVia/CreateZone calls wrote.
func TestV10BoardMutationStillLoadsInRealKiCad10(t *testing.T) {
	cli := kicad10CLIPath(t)
	if cli == "" {
		t.Skip("real KiCad 10 kicad-cli not found at tmp/kicad10/ -- see backend/testdata/boards/SOURCES.md's small_v10.kicad_pcb entry for how to obtain it")
	}

	src, err := os.ReadFile("../../testdata/boards/small_v10.kicad_pcb")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading small_v10.kicad_pcb: %v", err)
	}
	s := newTestSession(t, string(src))

	if !s.NetTable.Synthesized() {
		t.Fatal("small_v10.kicad_pcb: NetTable.Synthesized() = false, want true (this file has no root net table, per KiCad 10's own format change)")
	}
	netName := s.NetTable.Name(1)
	if netName == "" {
		t.Fatal("small_v10.kicad_pcb: no net at code 1 -- test fixture assumption broken")
	}

	segID := "aaaaaaaa-0000-0000-0000-000000000001"
	if err := s.CreateSegment(segID, CreateSegmentParams{
		StartX: 100, StartY: 100, EndX: 105, EndY: 100, Width: 0.25, Layer: "F.Cu", Net: 1,
	}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	segNode := s.Index[segID]
	netNode := segNode.Child("net")
	if got := kicad.AtomValue(netNode.ChildAt(1)); got != netName || netNode.NumChildren() != 2 {
		t.Fatalf("new segment's (net ...) field = %s, want a single bare name %q (KiCad 10 shape)", kicad.SerializeNode(netNode), netName)
	}

	viaID := "aaaaaaaa-0000-0000-0000-000000000002"
	if err := s.CreateVia(viaID, CreateViaParams{
		X: 110, Y: 100, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
	}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}

	zoneID := "aaaaaaaa-0000-0000-0000-000000000003"
	if _, err := s.CreateZone(zoneID, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: netName, ConnectPadsSolid: true,
		Outline:   []ZonePoint{{X: 150, Y: 150}, {X: 160, Y: 150}, {X: 160, Y: 160}, {X: 150, Y: 160}},
		Clearance: 0.2, MinThickness: 0.2, ThermalGap: 0.5, ThermalBridgeWidth: 0.5,
	}); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	zoneNode := s.Index[zoneID]
	zoneNetNode := zoneNode.Child("net")
	if got := kicad.AtomValue(zoneNetNode.ChildAt(1)); got != netName || zoneNetNode.NumChildren() != 2 {
		t.Fatalf("new zone's (net ...) field = %s, want a single bare name %q (KiCad 10 shape, net_name collapsed into it)", kicad.SerializeNode(zoneNetNode), netName)
	}
	if !zoneNode.Child("net_name").IsNil() {
		t.Fatalf("new zone still has a separate (net_name ...) sibling -- KiCad 10 collapses it into (net \"NAME\")")
	}

	out := []byte(kicad.Serialize(s.Doc))
	outPath := filepath.Join(t.TempDir(), "mutated_v10.kicad_pcb")
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		t.Fatalf("writing mutated file: %v", err)
	}

	cmd := exec.Command(cli, "pcb", "upgrade", "--force", outPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("real kicad-cli 10 rejected the mutated file (exit err %v):\n%s", err, output)
	}
	t.Logf("kicad-cli 10 pcb upgrade output: %s", output)
}
