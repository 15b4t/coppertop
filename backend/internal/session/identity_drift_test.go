package session

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// A node with no native uuid/tstamp is keyed by its position among root's
// children at load (kicad.ResolveTopLevelIdentities). Deleting a sibling
// used to shift every later such key in anything re-deriving ids from the
// live document, while s.Index kept the old numbering -- so a client that
// re-derived ids could address a different node (pre6-8,
// docs/history/spikes/pre_phase_6_findings.md). The session now owns the ids:
// they are assigned once and carried across Compact.

const driftBoard = "../../testdata/boards/teensy_cv_frontpanel.kicad_pcb"

func loadDriftSession(t *testing.T) *Session {
	t.Helper()
	src, err := os.ReadFile(driftBoard)
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	return New("drift", "drift", doc)
}

// firstDeletableID returns the id of the first indexed node, native or derived
// (not gr_line: undoing the delete of a gr_line on this old-format board
// errors with "missing a required field", a separate open issue).
func firstDeletableID(s *Session) string {
	for c := range s.Doc.Root().Children() {
		if c.Head() == "gr_line" || c.Kind() != kicad.KindList {
			continue
		}
		for id, n := range s.Index {
			if n == c {
				return id
			}
		}
	}
	return ""
}

func countDerived(ids map[kicad.Node]string) int {
	n := 0
	for _, id := range ids {
		if strings.HasPrefix(id, "\x00path:") {
			n++
		}
	}
	return n
}

func TestDerivedIdsStableAcrossDelete(t *testing.T) {
	s := loadDriftSession(t)
	before := s.NodeIdentities()
	if countDerived(before) == 0 {
		t.Skip("board has no derived-path ids")
	}
	del := firstDeletableID(s)
	if del == "" {
		t.Skip("board has no deletable indexed node")
	}
	deleted := s.Index[del]
	if err := s.DeleteObject(del); err != nil {
		t.Fatal(err)
	}
	after := s.NodeIdentities()
	for n, id := range before {
		if n == deleted {
			if _, still := after[n]; still {
				t.Errorf("deleted node still has an id")
			}
			continue
		}
		if after[n] != id {
			t.Fatalf("id of a surviving node changed after delete: %q -> %q", id, after[n])
		}
		if got := s.Index[id]; got != n {
			t.Fatalf("s.Index[%q] no longer resolves to its node", id)
		}
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if s.NodeIdentities()[deleted] != del {
		t.Errorf("undo of the delete did not restore the original id")
	}
}

func TestDerivedIdsStableAcrossCompact(t *testing.T) {
	s := loadDriftSession(t)
	del := firstDeletableID(s)
	if del == "" {
		t.Skip("board has no deletable indexed node")
	}
	if err := s.DeleteObject(del); err != nil {
		t.Fatal(err)
	}
	// Order-independent view of the ids before compaction, keyed by the
	// node's position among the children that survive the re-parse.
	var oldIDs []string
	byNode := s.NodeIdentities()
	for c := range s.Doc.Root().Children() {
		oldIDs = append(oldIDs, byNode[c]) // "" for unindexed kinds
	}
	if err := s.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	byNode = s.NodeIdentities()
	i := 0
	for c := range s.Doc.Root().Children() {
		if byNode[c] != oldIDs[i] {
			t.Fatalf("child %d: id %q changed to %q across Compact", i, oldIDs[i], byNode[c])
		}
		if id := oldIDs[i]; id != "" && s.Index[id] != c {
			t.Fatalf("child %d: s.Index[%q] does not resolve to it after Compact", i, id)
		}
		i++
	}
	if i != len(oldIDs) {
		t.Fatalf("child count changed across Compact: %d -> %d", len(oldIDs), i)
	}
}
