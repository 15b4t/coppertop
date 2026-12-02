package kicad

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestT1ByteExactRoundTrip is the blocking corpus round-trip test (T-1,
// the original planning notes §10.2): parse -> serialize must be byte-identical to the input for every
// real file in the benchmark corpus. It runs against whatever
// backend/testdata/boards/*.kicad_pcb files exist -- see that directory's
// README.md/SOURCES.md for which tiers are currently sourced.
//
// No longer CI-skipped (corrected 2026-09-10): this used to hard-skip
// whenever CI=true (GitHub Actions' own standard env var), because the
// corpus was entirely gitignored and a fresh CI checkout had an empty
// testdata/boards/ -- see the original planning notes RK-8. That made T-1, this
// project's own stated blocking correctness gate (CLAUDE.md non-negotiable
// #4), a permanent no-op in CI regardless of what it found. Since
// .gitignore now carves a small fixture subset back in specifically so CI
// can exercise it, T-1 runs for real here against whatever's actually
// present -- the zero-files check below still covers a genuinely empty
// corpus (e.g. a dev machine that hasn't run the sourcing step).
func TestT1ByteExactRoundTrip(t *testing.T) {
	boardsDir := "../../testdata/boards"
	entries, err := os.ReadDir(boardsDir)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", boardsDir, err)
	}

	tested := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".kicad_pcb" {
			continue
		}
		tested++
		t.Run(e.Name(), func(t *testing.T) {
			path := filepath.Join(boardsDir, e.Name())
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("reading %s: %v", path, err)
			}

			doc, err := ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got := Serialize(doc)
			if got != string(src) {
				reportRoundTripMismatch(t, string(src), got)
			}
		})
	}

	if tested == 0 {
		t.Skip("no *.kicad_pcb files in the benchmark corpus yet; see testdata/boards/README.md")
	}
}

// reportRoundTripMismatch finds and reports the first differing byte
// instead of dumping two multi-KB strings, since these files are large.
func reportRoundTripMismatch(t *testing.T, want, got string) {
	t.Helper()
	n := len(want)
	if len(got) < n {
		n = len(got)
	}
	for i := 0; i < n; i++ {
		if want[i] != got[i] {
			lo, hi := i-40, i+40
			if lo < 0 {
				lo = 0
			}
			if hi > n {
				hi = n
			}
			t.Fatalf("round-trip mismatch at byte %d (len want=%d got=%d)\n  want: %q\n  got:  %q",
				i, len(want), len(got), want[lo:hi], got[lo:min(hi, len(got))])
			return
		}
	}
	t.Fatalf("round-trip length mismatch: want %d bytes, got %d bytes", len(want), len(got))
}
