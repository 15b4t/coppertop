package session

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// drcCapableDockerBuild mirrors internal/batch/batch_test.go's own
// (unexported there) realKiCad9DockerBuild: the only real build in this
// project's toolchain with a `drc` subcommand at all (kicad-cli 7.0.11 has
// none). Skips -- never fails -- when Docker or the image isn't available
// locally, the same environment-capability-check convention
// internal/batch/batch_test.go and cmd/server/drc_test.go's
// requireDockerKiCad9 both already use.
func drcCapableDockerBuild(t *testing.T) batch.KiCadBuild {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping DRC-backed zonefill regression test")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally (docker pull kicad/kicad:9.0); skipping DRC-backed zonefill regression test")
	}
	return batch.KiCadBuild{
		Name:                     "kicad-9.0-docker",
		DockerImage:              "kicad/kicad:9.0",
		Supports:                 map[batch.Operation]bool{batch.OpDRC: true},
		MaxOpenableFormatVersion: 20241229,
	}
}

// boundaryStraddlingShortBoard is engineered, not sourced from the corpus,
// so the geometry is exact and independently verifiable by hand -- and
// structurally complete enough for a real kicad-cli DRC pass to actually
// open it (a bare footprint-only stub is refused outright with exit code 3,
// per cmd/server's uploadRealBoardForReadiness doc comment; this skeleton
// mirrors testdata/boards/small.kicad_pcb's own real general/paper/layers/
// setup/net-table/gr_line-Edge.Cuts-outline structure, trimmed to what DRC
// needs -- a board with no Edge.Cuts outline at all is a DIFFERENT DRC
// violation ("malformed outline") this fixture must not also trip).
//
// The one real object here, a via on net 2 ("SIG"), is centered at x=0.35 --
// safely INSIDE the 20x20 zone outline
// TestCreateZoneOverBoundaryStraddlingObstaclePassesRealDRC draws on net 1
// ("PWR") below (the via's own 0.3mm-radius body spans x 0.05-0.65, never
// crossing x=0) so this is a genuine, physically realizable "clearance ring
// straddles the boundary, obstacle body does not" placement, not the
// degenerate case of the obstacle's own copper crossing off the board.
// At the zone's own 0.2mm clearance, the via's expanded exclusion (radius
// 0.3 + 0.2 = 0.5, centered x=0.35) spans x -0.15 to 0.85 -- 0.15mm of it
// pokes past the outline's own x=0 edge: IntersectsRing true, ContainsRing
// false, the precise shape internal/zonefill's old boundary-skip bug
// (fill.go, ISS-02 Fix 1) used to drop entirely, which would leave the
// pour's own copper covering the via with ZERO clearance from a different
// net: a real short.
func boundaryStraddlingShortBoard() string {
	return `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(generator_version "9.0")
	(general
		(thickness 1.6)
	)
	(paper "A4")
	(layers
		(0 "F.Cu" signal)
		(2 "B.Cu" signal)
		(5 "F.SilkS" user)
		(7 "B.SilkS" user)
		(1 "F.Mask" user)
		(3 "B.Mask" user)
		(25 "Edge.Cuts" user)
	)
	(setup
		(pad_to_mask_clearance 0.051)
	)
	(net 0 "")
	(net 1 "PWR")
	(net 2 "SIG")
	(via (at 0.35 10) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 2) (uuid "22222222-2222-4222-8222-222222222222"))
	(gr_line (start -5 -5) (end 25 -5) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts") (uuid "33333333-3333-4333-8333-333333333331"))
	(gr_line (start 25 -5) (end 25 25) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts") (uuid "33333333-3333-4333-8333-333333333332"))
	(gr_line (start 25 25) (end -5 25) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts") (uuid "33333333-3333-4333-8333-333333333333"))
	(gr_line (start -5 25) (end -5 -5) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts") (uuid "33333333-3333-4333-8333-333333333334"))
)`
}

// TestCreateZoneOverBoundaryStraddlingObstaclePassesRealDRC is Fix 5's
// (ISS-02) real, end-to-end proof: creating a zone whose fill has to
// exclude a different-net obstacle straddling the outline boundary
// (boundaryStraddlingShortBoard, above) must produce a board a real
// kicad-cli DRC pass -- not a hand-rolled clearance check, the exact same
// internal/batch mechanism cmd/server's gateRunDRC and the
// POST /api/projects/{id}/drc endpoint already use -- reports CLEAN at that
// via.
//
// Before Fix 1, the old boundary-skip behavior dropped this exact hole
// entirely (see internal/zonefill/fill_test.go's
// TestFillObstacleStraddlingBoundaryIsClippedExactly, which proves the same
// geometry directly at the Ring level, without needing a real DRC run, for
// a fast/always-runnable regression check on the same fact this test
// verifies end to end). This test is the belt to that unit test's
// suspenders: proof the fixed geometry survives a REAL DRC pass, not just
// this project's own Ring math.
func TestCreateZoneOverBoundaryStraddlingObstaclePassesRealDRC(t *testing.T) {
	build := drcCapableDockerBuild(t)
	sandbox := batch.NewSandbox([]batch.KiCadBuild{build}, t.TempDir(), 1, 60*time.Second, 2_000_000)

	s := newTestSession(t, boundaryStraddlingShortBoard())

	id := kicad.NewUUID()
	degraded, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "PWR",
		Outline:   []ZonePoint{{X: 0, Y: 0}, {X: 20, Y: 0}, {X: 20, Y: 20}, {X: 0, Y: 20}},
		Clearance: 0.2, MinThickness: 0.15, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
	})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if degraded {
		t.Fatal("this scenario's hole is a convex circle straddling the boundary -- it should clip exactly (Fix 1), never degrade")
	}

	serialized := kicad.Serialize(s.Doc)

	result, err := sandbox.Run(context.Background(), batch.Request{
		Operation:         batch.OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             []byte(serialized),
		FileFormatVersion: 20241229,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.TimedOut {
		t.Fatal("DRC run timed out")
	}
	// OQ-14 (internal/batch): exit code is 0 whether or not violations were
	// found -- this check is deliberately unconditional, not "0 only if
	// clean," matching internal/batch/batch_test.go's own DRC assertions.
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 (violations-found still exits 0); stderr = %s", result.ExitCode, result.Stderr)
	}
	reportBytes, ok := result.OutputFiles["board.json"]
	if !ok {
		keys := make([]string, 0, len(result.OutputFiles))
		for k := range result.OutputFiles {
			keys = append(keys, k)
		}
		t.Fatalf("no board.json in DRC output (keys: %v)", keys)
	}
	var report struct {
		Violations []struct {
			Severity    string `json:"severity"`
			Type        string `json:"type"`
			Description string `json:"description"`
			Items       []struct {
				UUID        string `json:"uuid"`
				Description string `json:"description"`
				Pos         struct {
					X float64 `json:"x"`
					Y float64 `json:"y"`
				} `json:"pos"`
			} `json:"items"`
		} `json:"violations"`
	}
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("unmarshaling DRC report: %v\nraw: %s", err, reportBytes)
	}
	// This fixture is deliberately minimal (a single via and a single
	// isolated zone, nothing else on either net) to keep the geometry
	// exactly controlled -- real, but irrelevant-to-this-fix DRC warnings
	// ("via_dangling": the via has no other same-net connection;
	// "isolated_copper": the pour connects to nothing else) are expected
	// and NOT what this test is checking. What matters, and must be zero,
	// is any clearance-family violation between the zone's fill and the
	// different-net via -- exactly the electrical short Fix 1 (boundary-
	// hole clipping) exists to prevent.
	var clearanceViolations []string
	for _, v := range report.Violations {
		if v.Type == "clearance" || v.Type == "hole_clearance" {
			clearanceViolations = append(clearanceViolations, v.Description)
		}
	}
	if len(clearanceViolations) != 0 {
		t.Logf("full report: %+v", report.Violations)
		t.Fatalf("real DRC reported %d clearance violation(s) against the fixed fill, want 0 -- this is exactly the electrical short Fix 1 (boundary-hole clipping) exists to prevent: %v",
			len(clearanceViolations), clearanceViolations)
	}
}
