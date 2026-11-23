package session

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// debugLogMutations is a temporary aid for diagnosing a fidelity mismatch --
// flip to true locally with a targeted reproduction, never commit as true.
var debugLogMutations = false

// assertOverlayFidelity is the literal mechanism proving S6-3's "zero
// user-visible change": overlay.Serialize(s.OverlaySnapshot()) must always
// reproduce exactly kicad.Serialize(s.Doc), the live arena's own
// authoritative serialization. Any divergence here means dual-write's
// bookkeeping has drifted from what actually happened to the document.
func assertOverlayFidelity(t *testing.T, s *Session, context string) {
	t.Helper()
	base, ov := s.OverlaySnapshot()
	got := overlay.Serialize(base, ov)
	want := kicad.Serialize(s.Doc)
	if got != want {
		t.Fatalf("%s: overlay-reconstructed document diverges from live s.Doc (want len %d, got len %d)\n%s",
			context, len(want), len(got), boundedDiff(want, got))
	}
}

// boundedDiff reports the first byte offset where a and b differ, plus a
// small window of context around it -- never the full documents, which on a
// real multi-megabyte corpus board would make a failing test's own output
// unusable (and, in this project's sandboxed test-runner, get truncated
// mid-write).
func boundedDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	const window = 80
	start := i - window
	if start < 0 {
		start = 0
	}
	end := func(s string) int {
		e := i + window
		if e > len(s) {
			e = len(s)
		}
		return e
	}
	return fmt.Sprintf("first divergence at byte %d\n  want: ...%q...\n  got:  ...%q...",
		i, a[start:end(a)], b[start:end(b)])
}

func TestDualWriteEditObjectFidelity(t *testing.T) {
	src := `(kicad_pcb (net 0 "") (segment (start 1 2) (end 3 4) (width 0.25) (layer "F.Cu") (net 0) (uuid "11111111-1111-1111-1111-111111111111")))`
	s := newTestSession(t, src)
	assertOverlayFidelity(t, s, "before edit")

	if err := s.EditObject("11111111-1111-1111-1111-111111111111", EditObjectParams{Width: float64Ptr(0.5)}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after edit")

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undo")

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after redo")
}

// realTestBoard is testBoard's shape but with real newline+indent formatting
// (matching kicad.AppendTopLevel's own "\n  " default and how every real
// corpus board actually looks) rather than testBoard's single-line,
// space-separated layout. Needed specifically for CreatedSubtree fidelity
// tests: overlay.detectIndentUnit sniffs the indentation unit from Base's
// own last real child's Leading, so a single-line fixture (no child has a
// "\n"-prefixed Leading at all) makes it fall back to a plain space, and the
// overlay side then always prepends a newline before an appended node --
// diverging from AppendTopLevel's real behavior (which just copies the
// previous sibling's Leading verbatim) purely because the test fixture
// itself isn't shaped like any real KiCad file ever is, not because of a
// real bug. testBoard() itself is left untouched -- it's used pervasively by
// other, pre-existing tests that don't check this.
func realTestBoard() string {
	return "(kicad_pcb\n  (net 0 \"\")\n  (footprint \"R1\" (uuid \"" + testUUID + "\") (at 10 20 90))\n)\n"
}

func TestDualWriteCreateSegmentFidelity(t *testing.T) {
	s := newTestSession(t, realTestBoard())
	assertOverlayFidelity(t, s, "before create")

	id := kicad.NewUUID()
	if err := s.CreateSegment(id, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 0}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after create")

	// Edit the freshly created (still-pending) node before it's ever rebased --
	// exercises the "no-op if pending create" path in recordFieldOverlayLocked.
	if err := s.EditObject(id, EditObjectParams{Width: float64Ptr(0.9)}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after editing a pending create")
}

func TestDualWriteDeleteObjectFidelity(t *testing.T) {
	src := `(kicad_pcb (net 0 "") (segment (start 1 2) (end 3 4) (width 0.25) (layer "F.Cu") (net 0) (uuid "11111111-1111-1111-1111-111111111111")))`
	s := newTestSession(t, src)

	if err := s.DeleteObject("11111111-1111-1111-1111-111111111111"); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after delete")

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undo-of-delete")
}

func TestDualWriteCreateThenDeleteFidelity(t *testing.T) {
	s := newTestSession(t, realTestBoard())
	id := kicad.NewUUID()
	if err := s.CreateVia(id, CreateViaParams{X: 1, Y: 2, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 0}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after create")

	if err := s.DeleteObject(id); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after deleting the pending create")

	_, ov := s.OverlaySnapshot()
	if len(ov.Deletes) != 0 {
		t.Errorf("create-then-delete must not tombstone; got %d tombstones", len(ov.Deletes))
	}
	if len(ov.Creates) != 0 {
		t.Errorf("create-then-delete must remove the create entirely; got %d", len(ov.Creates))
	}
}

func TestDualWriteUndoRedoFidelity(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.Apply(testUUID, MoveCommand{X: 50, Y: 60}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after move")

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undo")

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after redo")
}

func TestDualWriteCompactRebasesOverlay(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.Apply(testUUID, MoveCommand{X: 50, Y: 60}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "before compact")

	if err := s.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after compact")

	_, ov := s.OverlaySnapshot()
	if len(ov.Patches) != 0 || len(ov.Deletes) != 0 || len(ov.Creates) != 0 {
		t.Errorf("Compact must clear the accumulated overlay; got %+v", ov)
	}
}

// TestDualWriteRotateAppendTriggersRebase exercises the from-zero-angle
// append case directly: a footprint with no (at ...) angle argument at all,
// rotated to a non-zero angle for the first time, appends a 3rd argument
// Base doesn't have -- unaddressable via FieldPatch, must trigger a rebase.
func TestDualWriteRotateAppendTriggersRebase(t *testing.T) {
	src := `(kicad_pcb (net 0 "") (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`
	s := newTestSession(t, src)
	assertOverlayFidelity(t, s, "before rotate")

	baseBefore, _ := s.OverlaySnapshot()

	if err := s.Apply(testUUID, RotateCommand{Angle: 45}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after first non-zero rotate")

	baseAfter, ov := s.OverlaySnapshot()
	if baseAfter.Root == baseBefore.Root {
		t.Error("expected a rebase (new Base) on the from-zero-angle append transition")
	}
	if len(ov.Patches) != 0 {
		t.Errorf("expected an empty overlay right after a rebase, got %d patches", len(ov.Patches))
	}

	// Undo (truncates the 3rd argument back off) must also stay exact,
	// including the symmetric case: live now has FEWER args than the
	// just-rebased Base, which is just as unaddressable as the append was.
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undoing the rebase-triggering rotate")
}

// TestDualWriteRotateTurnsPadsAndStaysExact: rotating rewrites the
// footprint's angle and every pad's absolute angle, which FieldPatch can't
// address one-by-one, so it rebases -- and the overlay must still match the
// live document exactly through undo and redo.
func TestDualWriteRotateTurnsPadsAndStaysExact(t *testing.T) {
	src := `(kicad_pcb (net 0 "") (footprint "R1" (uuid "` + testUUID + `") (at 10 20 90)
    (pad "1" smd rect (at -1 0 90) (size 1 1) (layers "F.Cu"))
    (pad "2" smd rect (at 1 0 90) (size 1 1) (layers "F.Cu"))))`
	s := newTestSession(t, src)

	if err := s.Apply(testUUID, RotateCommand{Angle: 180}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after rotate on an already-angled footprint")
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undoing the rotate")
	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after redoing the rotate")
}

func TestDualWriteFlipTriggersRebase(t *testing.T) {
	src := `(kicad_pcb (net 0 "") (footprint "R1" (uuid "` + testUUID + `") (layer "F.Cu") (at 10 20)
    (pad "1" smd rect (at -1 0) (size 1 1) (layers "F.Cu"))
    (pad "2" smd rect (at 1 0) (size 1 1) (layers "F.Cu"))))`
	s := newTestSession(t, src)
	baseBefore, _ := s.OverlaySnapshot()

	if err := s.Apply(testUUID, FlipCommand{}); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after flip")

	baseAfter, ov := s.OverlaySnapshot()
	if baseAfter.Root == baseBefore.Root {
		t.Error("expected a rebase on flip (multiple same-named pad children are unaddressable via FieldPatch)")
	}
	if len(ov.Patches) != 0 {
		t.Errorf("expected an empty overlay right after a rebase, got %d patches", len(ov.Patches))
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	assertOverlayFidelity(t, s, "after undoing the flip")
}

// TestDualWriteFidelityAcrossCorpus is the property test: many real corpus
// boards, many random weighted mutations each, asserting fidelity after
// every single one. This is what actually proves dual-write is correct
// across real, varied real-world content -- not just the hand-picked
// shapes above.
func TestDualWriteFidelityAcrossCorpus(t *testing.T) {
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
			// The corpus has grown to ~300MB total (several boards now
			// 50-85MB, e.g. jetson-agx-thor-baseboard.kicad_pcb,
			// vme-wren.kicad_pcb) since this test's 500-iterations-per-board
			// budget was set. assertOverlayFidelity's cost is dominated by
			// two full-tree serializations per iteration, so total work is
			// O(iterations * corpus size) regardless of overlay bookkeeping.
			// Each board's subtest is fully independent (its own
			// Session/rng/doc), so running them in parallel is sound -- but
			// measured alone it's NOT enough: several 50-85MB documents live
			// (and repeatedly re-serialized into fresh multi-ten-MB strings)
			// at once erodes most of the parallel speedup to GC/memory-
			// bandwidth pressure (measured: still running past 540s of a 9-
			// minute budget with t.Parallel() alone, on this sandbox's 12
			// cores). Combined with iterationsFor's per-board scaling below,
			// both together bring the real total under a couple of minutes.
			t.Parallel()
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
			s := New("corpus-fidelity", "corpus-fidelity", doc)
			rng := rand.New(rand.NewSource(1))
			nextID := deterministicIDGen()

			for i := 0; i < iterationsFor(len(src)); i++ {
				applyRandomMutation(t, s, rng, nextID)
				assertOverlayFidelity(t, s, fmt.Sprintf("iteration %d", i))
			}
		})
	}
	if tested == 0 {
		t.Skip("no *.kicad_pcb files in the benchmark corpus yet")
	}
}

// iterationsFor scales this test's per-board mutation count inversely with
// source size, floored at 40: the property under test (overlay bookkeeping
// stays byte-exact after N random mutations) is about mutation-handling
// *logic*, not board size, so a 5MB board already exercises the same
// choice/target space 500 iterations does -- a much bigger board doesn't
// need proportionally more draws to get equivalent real coverage, only
// proportionally more CPU per draw (a full double-serialize, see
// assertOverlayFidelity). Scaling iterations by 1/size keeps each board's
// own cost roughly constant instead of growing with the corpus's largest
// files. Reference size and floor picked from real measurement against this
// corpus (see this test's own t.Run doc comment): unscaled, the three
// largest boards alone cost several minutes each.
func iterationsFor(srcBytes int) int {
	const refSize = 5 * 1024 * 1024
	const maxIterations = 500
	const minIterations = 40
	if srcBytes <= refSize {
		return maxIterations
	}
	n := maxIterations * refSize / srcBytes
	if n < minIterations {
		return minIterations
	}
	return n
}

// deterministicIDGen returns a generator of unique, but fully deterministic
// (run-to-run identical), identity strings -- kicad.NewUUID's real
// randomness (crypto/rand, not this test's seeded rng) would otherwise make
// applyRandomMutation's picks impossible to reproduce: candidate lists are
// sorted before rng.Intn selects an index (see applyRandomMutation), but a
// freshly created node's random UUID sorts into a different position in
// that list on every run, so the SAME rng.Intn(len(list)) index ends up
// selecting a DIFFERENT logical node each time. Nothing validates identity
// strings are real UUIDs (they're stored as opaque quoted text), so a
// simple counter-based string is sufficient and fully reproducible.
func deterministicIDGen() func() string {
	n := 0
	return func() string {
		n++
		return fmt.Sprintf("test-created-%06d", n)
	}
}

// applyRandomMutation applies one randomly chosen, always-valid mutation to
// s: a footprint move/rotate/flip, an edit/delete of an existing indexed
// node, a fresh create of every supported kind, or an undo/redo. Never
// fatal on an expected miss (e.g. no unlocked footprint exists on this
// board) -- just falls through to a create, which always succeeds. nextID
// must be deterministic (see deterministicIDGen) for the whole sequence to
// be reproducible from a fixed rng seed.
func applyRandomMutation(t *testing.T, s *Session, rng *rand.Rand, nextID func() string) {
	t.Helper()

	// Every candidate list is sorted before rng.Intn picks an index: s.Index
	// is a map, and Go's map iteration order is randomized per process, not
	// just per seed -- without sorting, the exact same rand.Source produces
	// a DIFFERENT mutation sequence on every run, making a failure
	// impossible to reproduce deterministically (found the hard way while
	// debugging a real fidelity failure this test caught).
	unlockedFootprints := func() []string {
		var out []string
		for id, n := range s.Index {
			if n.Head() == "footprint" && !kicad.FootprintLocked(n) {
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out
	}
	editable := func() []string {
		var out []string
		for id, n := range s.Index {
			switch n.Head() {
			case "segment", "via":
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out
	}
	anyTarget := func() []string {
		out := make([]string, 0, len(s.Index))
		for id := range s.Index {
			out = append(out, id)
		}
		sort.Strings(out)
		return out
	}

	choice := rng.Intn(10)
	if debugLogMutations {
		t.Logf("choice=%d", choice)
	}
	switch choice {
	case 0, 1: // move/rotate/flip a footprint
		fps := unlockedFootprints()
		if len(fps) == 0 {
			break
		}
		id := fps[rng.Intn(len(fps))]
		sub := rng.Intn(3)
		if debugLogMutations {
			t.Logf("  footprint op sub=%d target=%s", sub, id)
		}
		switch sub {
		case 0:
			_ = s.Apply(id, MoveCommand{X: rng.Float64() * 100, Y: rng.Float64() * 100})
		case 1:
			_ = s.Apply(id, RotateCommand{Angle: float64(rng.Intn(4)) * 90})
		case 2:
			_ = s.Apply(id, FlipCommand{})
		}
		return
	case 2: // edit an existing segment/via
		ids := editable()
		if len(ids) == 0 {
			break
		}
		id := ids[rng.Intn(len(ids))]
		node := s.Index[id]
		switch node.Head() {
		case "segment":
			_ = s.EditObject(id, EditObjectParams{Width: float64Ptr(0.1 + rng.Float64())})
		case "via":
			_ = s.EditObject(id, EditObjectParams{Size: float64Ptr(0.3 + rng.Float64()), Drill: float64Ptr(0.1 + rng.Float64()*0.2)})
		}
		return
	case 3: // delete something
		ids := anyTarget()
		if len(ids) == 0 {
			break
		}
		id := ids[rng.Intn(len(ids))]
		if node := s.Index[id]; node.Head() == "footprint" && kicad.FootprintLocked(node) {
			break
		}
		if debugLogMutations {
			t.Logf("  delete target=%s kind=%s", id, s.Index[id].Head())
		}
		_ = s.DeleteObject(id)
		return
	case 4:
		id := nextID()
		_ = s.CreateSegment(id, CreateSegmentParams{
			StartX: rng.Float64() * 100, StartY: rng.Float64() * 100,
			EndX: rng.Float64() * 100, EndY: rng.Float64() * 100,
			Width: 0.25, Layer: "F.Cu", Net: 0,
		})
		return
	case 5:
		id := nextID()
		_ = s.CreateVia(id, CreateViaParams{
			X: rng.Float64() * 100, Y: rng.Float64() * 100,
			Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 0,
		})
		return
	case 6:
		id := nextID()
		_ = s.CreateGraphic(id, CreateGraphicParams{
			StartX: rng.Float64() * 100, StartY: rng.Float64() * 100,
			EndX: rng.Float64() * 100, EndY: rng.Float64() * 100,
			Width: 0.15, Layer: "F.SilkS",
		})
		return
	case 7:
		id := nextID()
		_ = s.CreateText(id, CreateTextParams{
			Text: "T", X: rng.Float64() * 100, Y: rng.Float64() * 100,
			Angle: 0, Layer: "F.SilkS", Height: 1, Thickness: 0.15,
		})
		return
	case 8:
		if _, _, _, err := s.Undo(); err == nil {
			return
		}
	case 9:
		if _, _, _, err := s.Redo(); err == nil {
			return
		}
	}

	// Fallback: whatever branch above declined (empty candidate set, or
	// nothing to undo/redo) always succeeds with a fresh create, so every
	// iteration performs a real mutation.
	id := nextID()
	_ = s.CreateVia(id, CreateViaParams{X: rng.Float64() * 100, Y: rng.Float64() * 100, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 0})
}

// TestUndoDeleteOfAmbiguousIdentityNodeStaysInPlace is the minimal,
// deterministic regression test for a real bug TestDualWriteFidelityAcrossCorpus
// found against blemoisture.kicad_pcb once kicad.ResolveTopLevelIdentities
// started giving every no-identity/colliding-identity node its own
// addressable derived-path key: deleting, then undoing the delete of, such
// a node was silently recorded as a brand-new CreatedSubtree (always
// end-appended, docs/architecture.md §3.5) instead of reappearing at its
// real, original position -- because recordDisappearLocked's own
// ambiguous-identity rebase never records a Tombstone for such a node in
// the first place (nothing for recordAppear's a.deletes[identity] branch
// to clear), and recordAppearLocked (before this test's own fix) had no
// symmetric ambiguity check to catch that. This board has no native
// identity on its (net ...)/(segment ...) nodes at all (real KiCad 7
// behavior for a hand-authored board with no footprints -- see
// filmscanner.kicad_pcb's own SOURCES.md entry for the same real-world
// shape), so its one segment is exactly the always-ambiguous ("") case.
func TestUndoDeleteOfAmbiguousIdentityNodeStaysInPlace(t *testing.T) {
	const src = `(kicad_pcb
  (version 20221018)
  (generator "pcbnew")
  (generator_version "7.0")
  (general
    (thickness 1.6)
  )
  (paper "A4")
  (layers
    (0 "F.Cu" signal)
    (31 "B.Cu" signal)
  )
  (setup
  )
  (net 0 "")
  (segment (start 0 0) (end 1 1) (width 0.25) (layer "F.Cu") (net 0))
  (segment (start 2 2) (end 3 3) (width 0.25) (layer "F.Cu") (net 0))
  (segment (start 4 4) (end 5 5) (width 0.25) (layer "F.Cu") (net 0))
)
`
	doc, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	s := New("undo-ambiguous-test", "undo-ambiguous-test", doc)

	var targetID string
	for id, n := range s.Index {
		if n.Head() == "segment" {
			targetID = id
			break
		}
	}
	if targetID == "" {
		t.Fatal("test fixture assumption broken: no segment found in s.Index")
	}
	if kicad.NodeIdentity(s.Index[targetID]) != "" {
		t.Fatal("test fixture assumption broken: chosen segment unexpectedly has a native identity")
	}

	if err := s.DeleteObject(targetID); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	assertOverlayFidelity(t, s, "after delete")

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	assertOverlayFidelity(t, s, "after undo")

	if got := kicad.Serialize(s.Doc); got != src {
		t.Fatalf("undo did not restore the original document exactly\nwant:\n%s\ngot:\n%s", src, got)
	}
}
