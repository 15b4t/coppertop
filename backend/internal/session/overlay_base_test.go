package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// TestNewBaseFromRoundTripsAcrossCorpus is deliberately isolated from the
// accumulator/hooks built on top of newBaseFrom: it exists to catch the
// Trailing-bytes bug (see newBaseFrom's own doc comment) in complete
// isolation, before any other dual-write code exists to obscure a failure's
// cause.
func TestNewBaseFromRoundTripsAcrossCorpus(t *testing.T) {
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
			src, err := os.ReadFile(filepath.Join(boardsDir, e.Name()))
			if err != nil {
				if os.IsNotExist(err) {
					t.Skip("test data not present; run scripts/fetch-test-boards.sh")
				}
				t.Fatal(err)
			}
			doc, err := kicad.ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			base := newBaseFrom(doc)
			got := overlay.Serialize(base)
			if got != string(src) {
				if len(got) != len(src) {
					t.Fatalf("newBaseFrom round-trip length mismatch: got %d bytes, want %d (diff %d) -- likely the Trailing-bytes bug",
						len(got), len(src), len(src)-len(got))
				}
				t.Fatalf("newBaseFrom round-trip mismatch on %s", e.Name())
			}
		})
	}
	if tested == 0 {
		t.Skip("no *.kicad_pcb files in the benchmark corpus yet")
	}
}

// TestNewBaseFromIsIndependent confirms Base is a genuinely separate
// Document: mutating the live doc afterward must not change what Base
// serializes to.
func TestNewBaseFromIsIndependent(t *testing.T) {
	doc, err := kicad.ParseAsPCB(context.Background(), testBoard())
	if err != nil {
		t.Fatal(err)
	}
	base := newBaseFrom(doc)
	before := overlay.Serialize(base)

	s := New("sess-1", "proj-1", doc)
	if err := s.Apply(testUUID, MoveCommand{X: 999, Y: 999}); err != nil {
		t.Fatal(err)
	}

	after := overlay.Serialize(base)
	if after != before {
		t.Error("mutating the live document changed what an already-built Base serializes to")
	}
}
