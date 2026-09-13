package session

import (
	"context"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

func testNode(t *testing.T) kicad.Node {
	t.Helper()
	doc, err := kicad.ParseAsPCB(context.Background(), `(kicad_pcb (via (at 1 2) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 0) (uuid "11111111-1111-1111-1111-111111111111")))`)
	if err != nil {
		t.Fatal(err)
	}
	return doc.Root().Child("via")
}

func TestAccumulatorRecordPatchLastWriterWins(t *testing.T) {
	a := newOverlayAccumulator()
	id := overlay.NodeIdentity("11111111-1111-1111-1111-111111111111")

	a.recordPatch(id, []string{"width"}, 1, "0.25")
	a.recordPatch(id, []string{"width"}, 1, "0.5")

	ov := a.snapshot()
	if len(ov.Patches) != 1 {
		t.Fatalf("len(Patches) = %d, want 1 (second recordPatch must overwrite, not append)", len(ov.Patches))
	}
	if ov.Patches[0].Value != "0.5" {
		t.Errorf("Patches[0].Value = %q, want %q (last writer must win)", ov.Patches[0].Value, "0.5")
	}
}

func TestAccumulatorRecordPatchDistinctKeysDontCollide(t *testing.T) {
	a := newOverlayAccumulator()
	id := overlay.NodeIdentity("11111111-1111-1111-1111-111111111111")

	a.recordPatch(id, []string{"size"}, 1, "0.8")
	a.recordPatch(id, []string{"drill"}, 1, "0.4")

	ov := a.snapshot()
	if len(ov.Patches) != 2 {
		t.Fatalf("len(Patches) = %d, want 2 (distinct paths must not collide)", len(ov.Patches))
	}
}

func TestAccumulatorCreateThenDeleteNeverTombstones(t *testing.T) {
	a := newOverlayAccumulator()
	id := overlay.NodeIdentity("22222222-2222-2222-2222-222222222222")
	node := testNode(t)

	a.recordAppear(id, node)
	if !a.isPendingCreate(id) {
		t.Fatal("expected id to be a pending create after recordAppear")
	}
	a.recordDisappear(id)

	ov := a.snapshot()
	if len(ov.Creates) != 0 {
		t.Errorf("len(Creates) = %d, want 0 (create-then-delete must remove the create entirely)", len(ov.Creates))
	}
	if len(ov.Deletes) != 0 {
		t.Errorf("len(Deletes) = %d, want 0 (create-then-delete must NOT tombstone -- overlay.Serialize doesn't suppress a tombstoned create)", len(ov.Deletes))
	}
}

func TestAccumulatorDeleteThenUndoClearsTombstone(t *testing.T) {
	a := newOverlayAccumulator()
	id := overlay.NodeIdentity("33333333-3333-3333-3333-333333333333")

	a.recordDisappear(id) // real base node deleted
	ov := a.snapshot()
	if len(ov.Deletes) != 1 {
		t.Fatalf("len(Deletes) = %d, want 1 after delete", len(ov.Deletes))
	}

	a.recordAppear(id, testNode(t)) // undo of that delete
	ov = a.snapshot()
	if len(ov.Deletes) != 0 {
		t.Errorf("len(Deletes) = %d, want 0 (undo-of-delete must clear the tombstone)", len(ov.Deletes))
	}
	if len(ov.Creates) != 0 {
		t.Errorf("len(Creates) = %d, want 0 (undo-of-delete must NOT add a duplicate create -- untombstoning restores original position for free)", len(ov.Creates))
	}
}

func TestAccumulatorSequencePositionsAreUnique(t *testing.T) {
	a := newOverlayAccumulator()
	node := testNode(t)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id := overlay.NodeIdentity(kicad.NewUUID())
		a.recordAppear(id, node)
	}
	ov := a.snapshot()
	if len(ov.Creates) != 100 {
		t.Fatalf("len(Creates) = %d, want 100", len(ov.Creates))
	}
	for _, c := range ov.Creates {
		if seen[c.SequencePosition] {
			t.Fatalf("duplicate SequencePosition %q", c.SequencePosition)
		}
		seen[c.SequencePosition] = true
	}
}
