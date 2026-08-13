package batch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// realKiCad7Build finds the real installed kicad-cli on PATH and describes
// exactly what this project has verified it can do -- confirmed by hand
// against a real invocation (see this file's own tests, and
// docs/architecture/phase_02.md Δ3) before being written here, not guessed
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
			OpPCBExportSVG:     true,
			OpPCBExportGerbers: true,
			OpPCBExportDrill:   true,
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
		t.Fatalf("reading medium.kicad_pcb: %v", err)
	}
	return data
}

func smallBoard(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "small.kicad_pcb"))
	if err != nil {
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
// (docs/architecture/phase_02.md Δ3) -- verified here by using the file's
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

// TestScratchDirectoryIsWipedAfterJob confirms Δ3's "wipe unconditionally"
// rule: no batch-* directories survive past Run returning.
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

func mapKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
