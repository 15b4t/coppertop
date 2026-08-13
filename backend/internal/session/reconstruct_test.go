package session

import (
	"context"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestReconstructMatchesLiveSessionAtEachStep(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	live, err := kicad.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	liveSess := New("live", "p1", live)

	moves := []struct{ x, y float64 }{{15, 25}, {30, 40}, {99, 88}}
	var entries []ReplayEntry
	for _, m := range moves {
		if err := liveSess.Apply(testUUID, MoveCommand{X: m.x, Y: m.y}); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		entries = append(entries, ReplayEntry{
			Action: ActionMoveComponent, TargetUUID: testUUID,
			Params: mustJSON(t, map[string]float64{"x": m.x, "y": m.y}),
		})

		// Reconstruct "as of this point" using only the entries so far, and
		// confirm it matches the live session's state at the same point --
		// this is exactly what a download of a superseded (non-checkpoint)
		// revision needs (architecture Δ2).
		gotSerialized, gotDocVersion, err := Reconstruct(context.Background(), []byte(src), entries)
		if err != nil {
			t.Fatalf("Reconstruct: %v", err)
		}
		if gotDocVersion != liveSess.DocVersion {
			t.Errorf("Reconstruct doc_version = %d, want %d", gotDocVersion, liveSess.DocVersion)
		}
		if wantSerialized := kicad.Serialize(liveSess.Doc); gotSerialized != wantSerialized {
			t.Errorf("Reconstruct mismatch after move (%v,%v):\n  want: %q\n  got:  %q", m.x, m.y, wantSerialized, gotSerialized)
		}
	}
}

func TestReconstructWithNoEntriesReturnsSourceUnchanged(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`
	got, docVersion, err := Reconstruct(context.Background(), []byte(src), nil)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	if docVersion != 0 {
		t.Errorf("docVersion = %d, want 0", docVersion)
	}
	if got != src {
		t.Errorf("Reconstruct with no entries = %q, want source unchanged %q", got, src)
	}
}
