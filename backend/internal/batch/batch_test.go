package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// realKiCad7Build finds the real installed kicad-cli on PATH and describes
// exactly what this project has verified it can do -- confirmed by hand
// against a real invocation (see this file's own tests, and
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
// two KiCad builds, not one") before being written here, not guessed
// from a version number. MaxOpenableFormatVersion is set to exactly the one
// confirmed-openable value (medium.kicad_pcb's), not a guessed boundary
// between it and the confirmed-unopenable small/large.kicad_pcb version --
// a real KiCad-7-era file with a version number between the two might also
// open fine, but there is no evidence of that, and rejecting it as
// "too new" is the safe-direction mistake to make, not the unsafe one.
func realKiCad7Build(t *testing.T) KiCadBuild {
	t.Helper()
	path, err := exec.LookPath("kicad-cli")
	if err != nil {
		t.Skip("kicad-cli not found on PATH; skipping real-invocation batch tests")
	}
	return KiCadBuild{
		Name:       "kicad-7.0.11",
		BinaryPath: path,
		Supports: map[Operation]bool{
			OpPCBExportSVG:        true,
			OpPCBExportGerbers:    true,
			OpPCBExportDrill:      true,
			OpPCBExportPosition:   true,
			OpPCBExportFabDrawing: true,
		},
		MaxOpenableFormatVersion: 20221018,
	}
}

func testSandbox(t *testing.T) *Sandbox {
	t.Helper()
	build := realKiCad7Build(t)
	return NewSandbox([]KiCadBuild{build}, t.TempDir(), 2, 15*time.Second, 2_000_000)
}

func mediumBoard(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "medium.kicad_pcb"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading medium.kicad_pcb: %v", err)
	}
	return data
}

func smallBoard(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "small.kicad_pcb"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading small.kicad_pcb: %v", err)
	}
	return data
}

// TestPCBExportSVGAgainstRealBoard is a real, end-to-end invocation (no
// mocks): the sandbox actually execs kicad-cli against a real corpus board
// and gets back a real SVG.
func TestPCBExportSVGAgainstRealBoard(t *testing.T) {
	s := testSandbox(t)
	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportSVG,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
		ExtraArgs:         []string{"--layers", "F.Cu,B.Cu,Edge.Cuts"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	svg, ok := result.OutputFiles["board.svg"]
	if !ok {
		t.Fatalf("OutputFiles = %v, want a board.svg entry", mapKeys(result.OutputFiles))
	}
	if len(svg) == 0 {
		t.Error("board.svg is empty")
	}
	if result.BuildUsed != "kicad-7.0.11" {
		t.Errorf("BuildUsed = %q, want kicad-7.0.11", result.BuildUsed)
	}
}

// TestPCBExportGerbersAgainstRealBoard confirms the directory-output shape
// (multiple files, unlike svg's single file) works end to end.
func TestPCBExportGerbersAgainstRealBoard(t *testing.T) {
	s := testSandbox(t)
	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportGerbers,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	if len(result.OutputFiles) < 10 {
		t.Errorf("gerbers produced %d files, want at least 10 (one per layer)", len(result.OutputFiles))
	}
}

func TestPCBExportDrillAgainstRealBoard(t *testing.T) {
	s := testSandbox(t)
	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportDrill,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	if len(result.OutputFiles) == 0 {
		t.Error("drill export produced no output files")
	}
}

// TestFileVersionTooNewIsRefusedWithoutInvokingKiCad confirms the
// version-capability model actually gates on real data: a KiCad-9-format
// board (small.kicad_pcb) is refused before ever execing kicad-cli, the
// same real refusal this project confirmed by hand
// (docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
// two KiCad builds, not one") -- verified here by using the file's
// *real* format version (20241229), not a synthetic one.
func TestFileVersionTooNewIsRefusedWithoutInvokingKiCad(t *testing.T) {
	s := testSandbox(t)
	_, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportSVG,
		InputFilename:     "board.kicad_pcb",
		Input:             smallBoard(t),
		FileFormatVersion: 20241229,
	})
	if !errors.Is(err, ErrFileVersionTooNew) {
		t.Errorf("Run err = %v, want ErrFileVersionTooNew", err)
	}
}

func TestUnsupportedOperationIsRefused(t *testing.T) {
	s := testSandbox(t)
	_, err := s.Run(context.Background(), Request{
		Operation:         OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if !errors.Is(err, ErrUnsupportedOperation) {
		t.Errorf("Run err = %v, want ErrUnsupportedOperation (7.0.11 has no drc subcommand)", err)
	}
}

// TestScratchDirectoryIsWipedAfterJob confirms the sandbox's "wipe
// unconditionally" rule (docs/architecture/manufacturing-and-batch-tooling.md's
// "The sandbox: two KiCad builds, not one"): no batch-* directories
// survive past Run returning.
func TestScratchDirectoryIsWipedAfterJob(t *testing.T) {
	workDir := t.TempDir()
	build := realKiCad7Build(t)
	s := NewSandbox([]KiCadBuild{build}, workDir, 2, 15*time.Second, 2_000_000)

	if _, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportSVG,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	entries, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("workDir has %d leftover entries after Run, want 0", len(entries))
	}
}

// TestTimeoutKillsProcessGroup confirms a job that runs past its timeout is
// actually killed (TimedOut reported), against a deliberately absurd
// timeout -- this doesn't prove sub-process-group children are killed
// (kicad-cli export doesn't spawn any), but does confirm the timeout path
// itself fires and reports correctly rather than hanging the caller.
func TestTimeoutKillsProcessGroup(t *testing.T) {
	build := realKiCad7Build(t)
	s := NewSandbox([]KiCadBuild{build}, t.TempDir(), 2, 1*time.Nanosecond, 2_000_000)

	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportGerbers,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !result.TimedOut {
		t.Error("TimedOut = false, want true for a 1ns timeout")
	}
}

// realKiCad9DockerBuild describes the real kicad/kicad:9.0 Docker image,
// verified by hand (docs/architecture/manufacturing-and-batch-tooling.md's
// "The sandbox: two KiCad builds, not one", OQ-15 resolution)
// against all three corpus boards before being written here: it opens
// medium.kicad_pcb (KiCad-7-era) and small/large.kicad_pcb (KiCad-9-era)
// alike, and has a real drc subcommand 7.0.11 lacks entirely. Skips (not
// fails) if Docker isn't available, matching this file's existing
// kicad-cli-not-on-PATH skip convention -- this is an environment
// capability check, not a test bug.
func realKiCad9DockerBuild(t *testing.T) KiCadBuild {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping Docker-backed batch tests")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally (docker pull kicad/kicad:9.0); skipping")
	}
	return KiCadBuild{
		Name:        "kicad-9.0-docker",
		DockerImage: "kicad/kicad:9.0",
		Supports: map[Operation]bool{
			OpDRC:          true,
			OpERC:          true,
			OpSchExportBOM: true,
		},
		// Verified openable: both KiCad-7-era (medium, 20221018) and
		// KiCad-9-era (small/large, 20241229) corpus files.
		MaxOpenableFormatVersion: 20241229,
	}
}

func largeBoard(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "large.kicad_pcb"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading large.kicad_pcb: %v", err)
	}
	return data
}

// drcReport mirrors just the fields this project actually consumes from a
// real kicad-cli DRC JSON report (verified shape, see
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
// two KiCad builds, not one", OQ-4 resolution) -- not the full schema.
type drcReport struct {
	Violations []struct {
		Severity string `json:"severity"`
		Type     string `json:"type"`
		Items    []struct {
			UUID string `json:"uuid"`
		} `json:"items"`
	} `json:"violations"`
}

// TestDRCAgainstRealBoardViaDocker is a real, end-to-end invocation against
// the Docker-backed KiCad 9.0 build: medium.kicad_pcb has real, pre-existing
// clearance violations (this is a real corpus board, not a synthetic
// fixture seeded with one deliberately -- confirmed by hand to already
// contain over a thousand), so this doubles as S2-3's "at least one
// violation mapped back to a real on-canvas UUID" proof without needing a
// separate seeded-violation fixture.
func TestDRCAgainstRealBoardViaDocker(t *testing.T) {
	build := realKiCad9DockerBuild(t)
	s := NewSandbox([]KiCadBuild{build}, t.TempDir(), 2, 60*time.Second, 2_000_000)

	result, err := s.Run(context.Background(), Request{
		Operation:         OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.TimedOut {
		t.Fatal("DRC run timed out")
	}
	// OQ-14: exit code is 0 whether or not violations were found -- this
	// assertion is deliberately unconditional, not "0 only if clean."
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 (violations-found still exits 0); stderr = %s", result.ExitCode, result.Stderr)
	}
	reportBytes, ok := result.OutputFiles["board.json"]
	if !ok {
		t.Fatalf("OutputFiles = %v, want a board.json entry", mapKeys(result.OutputFiles))
	}
	var report drcReport
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("unmarshaling DRC report: %v", err)
	}
	if len(report.Violations) == 0 {
		t.Fatal("medium.kicad_pcb produced zero violations, want at least one (this board is known to have real clearance violations)")
	}
	foundUUID := false
	for _, v := range report.Violations {
		for _, item := range v.Items {
			if item.UUID != "" {
				foundUUID = true
			}
		}
	}
	if !foundUUID {
		t.Error("no violation item carried a non-empty uuid; OQ-4 expected every item to")
	}
	if result.BuildUsed != "kicad-9.0-docker" {
		t.Errorf("BuildUsed = %q, want kicad-9.0-docker", result.BuildUsed)
	}
}

// TestDRCOpensKiCad9FormatBoardViaDocker confirms the version-split finding
// (medium.kicad_pcb is KiCad-7-era, small/large are KiCad-9-era, and 7.0.11
// alone can't open the latter) is actually resolved end to end by the
// Docker build, not just by MaxOpenableFormatVersion's own bookkeeping.
func TestDRCOpensKiCad9FormatBoardViaDocker(t *testing.T) {
	build := realKiCad9DockerBuild(t)
	// large.kicad_pcb takes ~42s of real DRC alone (docs/history/spikes/pre_phase_6_findings.md)
	// and `go test ./...` runs other packages in parallel, so 60s was flaky.
	s := NewSandbox([]KiCadBuild{build}, t.TempDir(), 2, 240*time.Second, 2_000_000)

	result, err := s.Run(context.Background(), Request{
		Operation:         OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             largeBoard(t),
		FileFormatVersion: 20241229,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	if _, ok := result.OutputFiles["board.json"]; !ok {
		t.Fatalf("OutputFiles = %v, want a board.json entry", mapKeys(result.OutputFiles))
	}
}

// TestDockerBuildScratchDirIsWipedAfterJob mirrors
// TestScratchDirectoryIsWipedAfterJob for the Docker code path -- confirms
// the bind-mounted scratch directory is cleaned up the same as the
// bare-process path's, and that no orphaned container is left registered
// under the generated name (docker run --rm plus this package's own
// RemoveAll of the host-side scratch dir).
func TestDockerBuildScratchDirIsWipedAfterJob(t *testing.T) {
	workDir := t.TempDir()
	build := realKiCad9DockerBuild(t)
	s := NewSandbox([]KiCadBuild{build}, workDir, 2, 60*time.Second, 2_000_000)

	if _, err := s.Run(context.Background(), Request{
		Operation:         OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	entries, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("workDir has %d leftover entries after Run, want 0", len(entries))
	}
}

func mapKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func arduinoSchematic(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "schematics", "Arduino_Uno.kicad_sch"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading Arduino_Uno.kicad_sch: %v", err)
	}
	return data
}

// TestPCBExportPositionAgainstRealBoard confirms the real pick-and-place
// (position file) shape: verified 2026-09-02 against kicad-cli 7.0.11, real
// header "Ref,Val,Package,PosX,PosY,Rot,Side".
func TestPCBExportPositionAgainstRealBoard(t *testing.T) {
	s := testSandbox(t)
	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportPosition,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	pos, ok := result.OutputFiles["board.csv"]
	if !ok {
		t.Fatalf("OutputFiles = %v, want a board.csv entry", mapKeys(result.OutputFiles))
	}
	header := string(pos[:min(len(pos), 40)])
	if !strings.Contains(header, "Ref,Val,Package,PosX,PosY,Rot,Side") {
		t.Errorf("position file does not start with the real header, got %q", header)
	}
	// A real designator/footprint pair, not just a well-formed empty file.
	if !strings.Contains(string(pos), "C_0402") {
		t.Error("position file does not contain a real footprint name from medium.kicad_pcb")
	}
}

// TestPCBExportFabDrawingAgainstRealBoard confirms real PDF output.
func TestPCBExportFabDrawingAgainstRealBoard(t *testing.T) {
	s := testSandbox(t)
	result, err := s.Run(context.Background(), Request{
		Operation:         OpPCBExportFabDrawing,
		InputFilename:     "board.kicad_pcb",
		Input:             mediumBoard(t),
		FileFormatVersion: 20221018,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	pdf, ok := result.OutputFiles["board.pdf"]
	if !ok {
		t.Fatalf("OutputFiles = %v, want a board.pdf entry", mapKeys(result.OutputFiles))
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("board.pdf does not start with the real PDF magic bytes, got %q", pdf[:min(len(pdf), 10)])
	}
}

// TestSchExportBOMAgainstRealSchematicViaDocker confirms the real BOM shape
// against the Docker-backed KiCad 9.0 build (7.0.11 has no `sch export bom`
// subcommand at all -- see OpSchExportBOM's own doc comment).
func TestSchExportBOMAgainstRealSchematicViaDocker(t *testing.T) {
	build := realKiCad9DockerBuild(t)
	s := NewSandbox([]KiCadBuild{build}, t.TempDir(), 2, 60*time.Second, 2_000_000)

	result, err := s.Run(context.Background(), Request{
		Operation:         OpSchExportBOM,
		InputFilename:     "schematic.kicad_sch",
		Input:             arduinoSchematic(t),
		FileFormatVersion: 20221206,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0; stderr = %s", result.ExitCode, result.Stderr)
	}
	bom, ok := result.OutputFiles["schematic.csv"]
	if !ok {
		t.Fatalf("OutputFiles = %v, want a schematic.csv entry", mapKeys(result.OutputFiles))
	}
	body := string(bom)
	if !strings.Contains(body, `"Refs","Value","Footprint","Qty","DNP"`) {
		t.Errorf("BOM does not start with the real, fixed header row, got %q", body[:min(len(body), 80)])
	}
	// Arduino_Uno.kicad_sch has 4 real connector symbols (J1-J4).
	for _, want := range []string{"J1", "J2", "J3", "J4"} {
		if !strings.Contains(body, want) {
			t.Errorf("BOM missing real reference designator %q", want)
		}
	}
}
