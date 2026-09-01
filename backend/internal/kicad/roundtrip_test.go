package kicad

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestT1ByteExactRoundTrip is the blocking corpus round-trip test (§6.4
// T-1): parse -> serialize must be byte-identical to the input for every
// real file in the benchmark corpus. It runs against whatever
// backend/testdata/boards/*.kicad_pcb files exist -- see that directory's
// README.md/SOURCES.md for which tiers are currently sourced.
//
// Skipped explicitly in CI: the corpus is gitignored (not committed --
// large.kicad_pcb alone was tripping GitHub's per-file size warning, see
// docs/ROADMAP.md RK-8), so a fresh CI checkout has an empty
// testdata/boards/. This is a deliberate, documented decision (skip when
// CI=true, GitHub Actions' own standard env var), not the same as the
// zero-files skip below -- that one is a real gap (an empty corpus on a
// dev machine that hasn't run the sourcing step yet); this one is expected
// and permanent until a corpus fetch mechanism exists.
func TestT1ByteExactRoundTrip(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("corpus is gitignored, not present in CI -- see docs/ROADMAP.md RK-8")
	}
	boardsDir := "../../testdata/boards"
	entries, err := os.ReadDir(boardsDir)
	if err != nil {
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

			doc, err := Parse(context.Background(), string(src))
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
