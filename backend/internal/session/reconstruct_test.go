package session

import (
	"context"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestReconstructMatchesLiveSessionAtEachStep(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	live, err := kicad.ParseAsPCB(context.Background(), src)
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
		// revision needs (see docs/architecture/storage-and-revisions.md).
		gotSerialized, gotDocVersion, err := Reconstruct(context.Background(), []byte(src), 0, entries)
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
	got, docVersion, err := Reconstruct(context.Background(), []byte(src), 0, nil)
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

// TestReconstructFromNonZeroBaseDocVersion is ISS-03's own correctness
// dependency: when source is a retained checkpoint's blob rather than the
// original upload, that checkpoint's own doc_version is non-zero, and the
// entries replayed against it only cover the delta since that checkpoint
// (store.CommandLog.FetchBetween) -- not "from doc_version 0". Without
// seeding Session.DocVersion at that checkpoint's doc_version before replay,
// the returned docVersion would be short by exactly that amount (New always
// zero-values DocVersion) and reconstructRevision's "reconstructed
// doc_version matches recorded" check would wrongly fail even though the
// document content replayed correctly.
func TestReconstructFromNonZeroBaseDocVersion(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	// Simulate a checkpoint taken after 3 live moves (its own doc_version is
	// 3), then reconstruct forward by 2 more moves from that checkpoint's
	// blob -- exactly reconstructRevision's base-switch shape.
	live, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	liveSess := New("live", "p1", live)
	for _, m := range []struct{ x, y float64 }{{1, 1}, {2, 2}, {3, 3}} {
		if err := liveSess.Apply(testUUID, MoveCommand{X: m.x, Y: m.y}); err != nil {
			t.Fatalf("Apply (building checkpoint): %v", err)
		}
	}
	checkpointDocVersion := liveSess.DocVersion // 3
	checkpointBlob := kicad.Serialize(liveSess.Doc)

	var deltaEntries []ReplayEntry
	for _, m := range []struct{ x, y float64 }{{4, 4}, {5, 5}} {
		if err := liveSess.Apply(testUUID, MoveCommand{X: m.x, Y: m.y}); err != nil {
			t.Fatalf("Apply (delta): %v", err)
		}
		deltaEntries = append(deltaEntries, ReplayEntry{
			Action: ActionMoveComponent, TargetUUID: testUUID,
			Params: mustJSON(t, map[string]float64{"x": m.x, "y": m.y}),
		})
	}
	wantDocVersion := liveSess.DocVersion // 5
	wantSerialized := kicad.Serialize(liveSess.Doc)

	gotSerialized, gotDocVersion, err := Reconstruct(context.Background(), []byte(checkpointBlob), checkpointDocVersion, deltaEntries)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	if gotDocVersion != wantDocVersion {
		t.Errorf("Reconstruct doc_version = %d, want %d (base %d + %d replayed entries)", gotDocVersion, wantDocVersion, checkpointDocVersion, len(deltaEntries))
	}
	if gotSerialized != wantSerialized {
		t.Errorf("Reconstruct from non-zero base mismatch:\n  want: %q\n  got:  %q", wantSerialized, gotSerialized)
	}
}
