package session

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// TestT2MutationDiffScoping applies random moves/rotations to real corpus
// boards and checks that serializing afterwards differs from the original
// only on (at ...) lines -- the mutation must not touch anything else in
// the file (T-2, docs/history/plan/phase_01.md §10.2).
func TestT2MutationDiffScoping(t *testing.T) {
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
				t.Fatal(err)
			}
			doc, err := kicad.ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			s := New("t2", "t2", doc)

			// s.Index now covers footprint/segment/via (BuildFullIndex), but MOVE/ROTATE only ever apply to a
			// footprint -- and locked footprints are legitimately
			// unmutatable (Session.Apply rejects them, see
			// TestApplyLockedFootprintRejected) -- both excluded from the
			// candidate pool so this test's random picks always land on a
			// footprint MOVE/ROTATE can actually apply to.
			uuids := make([]string, 0, len(s.Index))
			for u, fp := range s.Index {
				if fp.Head() != "footprint" || kicad.FootprintLocked(fp) {
					continue
				}
				uuids = append(uuids, u)
			}
			if len(uuids) == 0 {
				t.Skip("board has no unlocked footprints")
			}

			rng := rand.New(rand.NewSource(42))
			rng.Shuffle(len(uuids), func(i, j int) { uuids[i], uuids[j] = uuids[j], uuids[i] })
			n := min(10, len(uuids))
			targets := uuids[:n]

			for _, u := range targets {
				if err := s.Apply(u, MoveCommand{X: rng.Float64() * 100, Y: rng.Float64() * 100}); err != nil {
					t.Fatalf("Apply move %s: %v", u, err)
				}
				if err := s.Apply(u, RotateCommand{Angle: float64(rng.Intn(4)) * 90}); err != nil {
					t.Fatalf("Apply rotate %s: %v", u, err)
				}
			}

			got := kicad.Serialize(doc)
			assertOnlyAtLinesChanged(t, string(src), got)
		})
	}

	if tested == 0 {
		t.Skip("no *.kicad_pcb files in the benchmark corpus yet")
	}
}

func assertOnlyAtLinesChanged(t *testing.T, want, got string) {
	t.Helper()
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	if len(wantLines) != len(gotLines) {
		t.Fatalf("line count changed: want %d, got %d (a mutation must not add/remove lines)",
			len(wantLines), len(gotLines))
	}

	changed := 0
	for i := range wantLines {
		if wantLines[i] == gotLines[i] {
			continue
		}
		changed++
		if !strings.Contains(wantLines[i], "(at ") || !strings.Contains(gotLines[i], "(at ") {
			t.Errorf("line %d changed but is not an (at ...) line:\n  want: %q\n  got:  %q",
				i+1, wantLines[i], gotLines[i])
		}
	}
	if changed == 0 {
		t.Error("expected at least one changed line after applying mutations")
	}
}

// TestT5DuplicateRefFootprintsAllIndexed checks that footprints sharing the
// same ref (or missing one) are still all indexed and addressable by UUID
// (docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label"; T-5, docs/history/plan/phase_01.md §10.2): ref is a
// display label, never a key.
func TestT5DuplicateRefFootprintsAllIndexed(t *testing.T) {
	doc, err := kicad.ParseAsPCB(context.Background(), `(kicad_pcb
  (footprint "R_0603" (uuid "11111111-1111-1111-1111-111111111111") (at 0 0))
  (footprint "R_0603" (uuid "22222222-2222-2222-2222-222222222222") (at 1 1))
  (footprint "R_0603" (uuid "33333333-3333-3333-3333-333333333333") (at 2 2))
)`)
	if err != nil {
		t.Fatal(err)
	}
	s := New("t5", "t5", doc)

	if len(s.Index) != 3 {
		t.Fatalf("len(Index) = %d, want 3 (all duplicate-ref footprints must be indexed)", len(s.Index))
	}
	for _, u := range []string{
		"11111111-1111-1111-1111-111111111111",
		"22222222-2222-2222-2222-222222222222",
		"33333333-3333-3333-3333-333333333333",
	} {
		if s.Index[u].IsNil() {
			t.Errorf("footprint %s missing from index", u)
		}
	}

	// Mutating one duplicate-ref footprint by UUID must not affect the
	// others -- this is exactly the failure mode a ref-keyed index would
	// have (silently dropping or conflating colliding refs).
	if err := s.Apply("22222222-2222-2222-2222-222222222222", MoveCommand{X: 50, Y: 60}); err != nil {
		t.Fatal(err)
	}
	x0, y0, _, _ := kicad.AtPosition(s.Index["11111111-1111-1111-1111-111111111111"])
	x1, y1, _, _ := kicad.AtPosition(s.Index["22222222-2222-2222-2222-222222222222"])
	x2, y2, _, _ := kicad.AtPosition(s.Index["33333333-3333-3333-3333-333333333333"])
	if x0 != 0 || y0 != 0 {
		t.Errorf("footprint 1 moved unexpectedly: %v,%v", x0, y0)
	}
	if x1 != 50 || y1 != 60 {
		t.Errorf("footprint 2 = %v,%v, want 50,60", x1, y1)
	}
	if x2 != 2 || y2 != 2 {
		t.Errorf("footprint 3 moved unexpectedly: %v,%v", x2, y2)
	}
}
