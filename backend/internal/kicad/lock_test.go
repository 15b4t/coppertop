package kicad

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func footprintFromSrc(t *testing.T, src string) (*Document, Node) {
	t.Helper()
	doc, err := ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	var fp Node
	for c := range doc.Root().Children() {
		if c.Kind() == KindList && c.Head() == "footprint" {
			fp = c
		}
	}
	if fp.IsNil() {
		t.Fatal("footprint not found")
	}
	return doc, fp
}

func TestSetFootprintLockedOnUnlockedFootprint(t *testing.T) {
	doc, fp := footprintFromSrc(t, `(kicad_pcb (footprint "R_0402" (layer "F.Cu")
		(uuid "11111111-1111-1111-1111-111111111111") (at 0 0)))`)

	if FootprintLocked(fp) {
		t.Fatal("fixture should start unlocked")
	}
	doc.SetFootprintLocked(fp, true)
	if !FootprintLocked(fp) {
		t.Error("expected locked after SetFootprintLocked(true)")
	}
	// Real corpus position: (locked yes) is the footprint's first field,
	// before (layer ...) -- see SetFootprintLocked's own doc comment.
	first := fp.Child("locked")
	if first.IsNil() {
		t.Fatal("expected a (locked ...) child")
	}
	var seenLocked, seenLayer bool
	var lockedBeforeLayer bool
	for c := range fp.Children() {
		if c.Kind() != KindList {
			continue
		}
		switch c.Head() {
		case "locked":
			seenLocked = true
			lockedBeforeLayer = !seenLayer
		case "layer":
			seenLayer = true
		}
	}
	if !seenLocked || !lockedBeforeLayer {
		t.Errorf("expected (locked yes) before (layer ...), seenLocked=%v lockedBeforeLayer=%v", seenLocked, lockedBeforeLayer)
	}

	doc.SetFootprintLocked(fp, false)
	if FootprintLocked(fp) {
		t.Error("expected unlocked after SetFootprintLocked(false)")
	}
	if !fp.Child("locked").IsNil() {
		t.Error("expected no (locked ...) child left after unlocking")
	}
}

func TestSetFootprintLockedNormalizesTheOlderBareAtomForm(t *testing.T) {
	doc, fp := footprintFromSrc(t, `(kicad_pcb (footprint "otter:LFCSP" locked (layer "F.Cu")
		(tstamp 00000000-0000-0000-0000-000000000001) (at 0 0)))`)

	if !FootprintLocked(fp) {
		t.Fatal("fixture should start locked (bare atom form)")
	}

	// Setting true again should normalize to the modern child-list form
	// and drop the bare atom, even though it's already "locked" either way.
	doc.SetFootprintLocked(fp, true)
	if !FootprintLocked(fp) {
		t.Error("expected still locked")
	}
	if fp.Child("locked").IsNil() {
		t.Error("expected the modern (locked yes) child form after normalizing")
	}
	for c := range fp.Children() {
		if c.Kind() == KindAtom && c.Raw() == "locked" {
			t.Error("expected the bare locked atom to be gone after normalizing")
		}
	}

	doc.SetFootprintLocked(fp, false)
	if FootprintLocked(fp) {
		t.Error("expected unlocked after SetFootprintLocked(false)")
	}
}

// TestSetFootprintLockedRealCorpus round-trips against a real, already
// unlocked footprint (medium.kicad_pcb) -- locking then unlocking it must
// leave FootprintLocked reporting false again, and must not touch any
// other footprint's own bytes (spot-checked via a second, untouched
// footprint's FootprintLocked result staying the same).
func TestSetFootprintLockedRealCorpus(t *testing.T) {
	path := filepath.Join("../../testdata/boards", "medium.kicad_pcb")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("corpus file not present: %v", err)
	}
	doc, err := ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	idx := BuildIndex(doc.Root())

	fp, ok := idx["00000000-0000-0000-0000-00005fb219fb"] // ordinary R_0402, unlocked
	if !ok {
		t.Fatal("fixture footprint not found")
	}
	otherLockedFp, ok := idx["00000000-0000-0000-0000-00005fb21dcf"] // bare-atom-locked
	if !ok {
		t.Fatal("other fixture footprint not found")
	}

	if FootprintLocked(fp) {
		t.Fatal("fixture should start unlocked")
	}
	doc.SetFootprintLocked(fp, true)
	if !FootprintLocked(fp) {
		t.Error("expected locked")
	}
	if !FootprintLocked(otherLockedFp) {
		t.Error("an unrelated footprint's own locked state must be untouched")
	}
	doc.SetFootprintLocked(fp, false)
	if FootprintLocked(fp) {
		t.Error("expected unlocked again")
	}
	if !FootprintLocked(otherLockedFp) {
		t.Error("an unrelated footprint's own locked state must still be untouched")
	}
}
