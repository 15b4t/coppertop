package session

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// TestKnownGapDerivedKeyDriftAfterDelete records an OPEN gap found by the
// pre-Phase-6 identity audit (docs/spikes/pre_phase_6_findings.md, pre6-8);
// it logs, it does not fail, until the gap is fixed.
//
// A node with no native uuid/tstamp is keyed by its ordinal position among
// root's children (kicad.ResolveTopLevelIdentities). s.Index is built once
// at load, but internal/view re-derives ids from the live document, and
// DELETE_OBJECT unlinks a child, so every later no-identity sibling's
// freshly derived id shifts by one while s.Index keeps the old numbering.
// A client that re-derives ids (reconnect/RESYNC/second tab) then sends an
// id that resolves server-side to a DIFFERENT node. Once fixed, flip the
// logging below into a t.Errorf.
func TestKnownGapDerivedKeyDriftAfterDelete(t *testing.T) {
	src, err := os.ReadFile("../../testdata/boards/teensy_cv_frontpanel.kicad_pcb")
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	s := New("drift", "drift", doc)
	keep := func(n kicad.Node) bool {
		switch n.Head() {
		case "footprint", "segment", "via", "zone", "gr_line", "gr_text":
			return n.Kind() == kicad.KindList
		}
		return false
	}
	_, before := kicad.ResolveTopLevelIdentities(doc.Root(), keep)
	var del string
	for c := range doc.Root().Children() {
		if id, ok := before[c]; ok && !strings.HasPrefix(id, "\x00path:") {
			del = id
			break
		}
	}
	if del == "" {
		t.Skip("board has no natively identified node")
	}
	if err := s.DeleteObject(del); err != nil {
		t.Fatal(err)
	}
	_, after := kicad.ResolveTopLevelIdentities(doc.Root(), keep)
	mismatch, total := 0, 0
	for n, viewID := range after {
		if !strings.HasPrefix(viewID, "\x00path:") {
			continue
		}
		total++
		if got, ok := s.Index[viewID]; !ok || got != n {
			mismatch++
		}
	}
	t.Logf("KNOWN GAP: after one DeleteObject, %d/%d derived-key nodes have a freshly derived id that no longer matches s.Index", mismatch, total)
}
