package main

import (
	"context"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

// TestNewBatchSandboxRunsRealDRCAgainstV10Board verifies the
// kicad-10.0.6-local build newBatchSandbox registers (export.go) actually
// works end to end -- a real DRC run against a real KiCad-10-format board,
// not just a config that builds. Skips gracefully when tmp/kicad10/ hasn't
// been set up on this machine (see backend/testdata/boards/SOURCES.md's
// small_v10.kicad_pcb entry), the same way every other optional-real-tool
// test in this codebase does.
func TestNewBatchSandboxRunsRealDRCAgainstV10Board(t *testing.T) {
	if kicad10CLIPath() == "" {
		t.Skip("real KiCad 10 kicad-cli not found at tmp/kicad10/ -- see backend/testdata/boards/SOURCES.md's small_v10.kicad_pcb entry")
	}

	src, err := os.ReadFile("../../testdata/boards/small_v10.kicad_pcb")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading small_v10.kicad_pcb: %v", err)
	}

	sandbox := newBatchSandbox(t.TempDir())
	if sandbox == nil {
		t.Fatal("newBatchSandbox returned nil despite tmp/kicad10/ being present")
	}

	result, err := sandbox.Run(context.Background(), batch.Request{
		Operation:         batch.OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             src,
		FileFormatVersion: 20260206,
	})
	if err != nil {
		t.Fatalf("Run(OpDRC) against a real v10 board: %v", err)
	}
	if result.BuildUsed != "kicad-10.0.6-local" {
		t.Errorf("BuildUsed = %q, want kicad-10.0.6-local (selectBuild should prefer the only build that can open a v10 file)", result.BuildUsed)
	}
	if _, ok := result.OutputFiles["board.json"]; !ok {
		t.Errorf("OutputFiles missing board.json; got keys %v", result.OutputFiles)
	}
}
