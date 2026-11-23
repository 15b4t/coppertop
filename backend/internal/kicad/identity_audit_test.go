package kicad

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIdentityAuditAcrossCorpus is the pre-Phase-6 addressing audit
// (tmp/planning/phase_06_ai_integration_plan.md, pre6-8): an agent
// addresses nodes only by the identity string BuildFullIndex gives them,
// so on every real corpus board every indexed-kind top-level node must map
// to exactly one distinct key (no aliasing, no omission), and a key must
// never be a bare `ref`.
func TestIdentityAuditAcrossCorpus(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatal(err)
	}
	var boards, nodes, native, derived int
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".kicad_pcb" {
			continue
		}
		src, err := os.ReadFile(filepath.Join("../../testdata/boards", e.Name()))
		if err != nil {
			if os.IsNotExist(err) {
				t.Skip("test data not present; run scripts/fetch-test-boards.sh")
			}
			t.Fatal(err)
		}
		doc, err := ParseAsPCB(context.Background(), string(src))
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		keep := func(n Node) bool { return n.Kind() == KindList && fullyIndexedTopLevelKinds[n.Head()] }
		byID, byNode := ResolveTopLevelIdentities(doc.Root(), keep)
		want := 0
		for c := range doc.Root().Children() {
			if keep(c) {
				want++
			}
		}
		if len(byID) != want || len(byNode) != want {
			t.Errorf("%s: %d indexed-kind nodes but %d keys (%d by node): aliasing or omission", e.Name(), want, len(byID), len(byNode))
		}
		for id, n := range byID {
			if byNode[n] != id {
				t.Errorf("%s: key %q does not round-trip through byNode", e.Name(), id)
			}
			if strings.HasPrefix(id, topLevelPathPrefix) {
				derived++
			} else {
				native++
			}
		}
		boards++
		nodes += want
	}
	if boards == 0 {
		t.Skip("no corpus boards on disk")
	}
	t.Logf("boards=%d addressable nodes=%d native=%d derived-path=%d", boards, nodes, native, derived)
}

// TestDerivedIdentityStabilityUnderDelete documents that the PURE function
// ResolveTopLevelIdentities is positional: re-running it after an earlier
// sibling is removed shifts a derived key. That is why a live session must
// never re-derive ids from its document -- session.Session owns them,
// assigns them once and carries them across Compact (see
// internal/session/identity_drift_test.go and
// docs/history/spikes/pre_phase_6_findings.md, pre6-8). It also asserts the shift
// is exactly the positional one, so any change to this behavior is noticed.
func TestDerivedIdentityStabilityUnderDelete(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatal(err)
	}
	keep := func(n Node) bool { return n.Kind() == KindList && fullyIndexedTopLevelKinds[n.Head()] }
	checked, shifted := 0, 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".kicad_pcb" {
			continue
		}
		src, err := os.ReadFile(filepath.Join("../../testdata/boards", e.Name()))
		if err != nil {
			if os.IsNotExist(err) {
				t.Skip("test data not present; run scripts/fetch-test-boards.sh")
			}
			t.Fatal(err)
		}
		doc, err := ParseAsPCB(context.Background(), string(src))
		if err != nil {
			t.Fatal(err)
		}
		root := doc.Root()
		_, before := ResolveTopLevelIdentities(root, keep)
		var firstNative, derivedNode Node
		haveNative, haveDerived := false, false
		for c := range root.Children() {
			id, ok := before[c]
			if !ok {
				continue
			}
			if !strings.HasPrefix(id, topLevelPathPrefix) {
				if !haveNative {
					firstNative, haveNative = c, true
				}
			} else if haveNative && !haveDerived {
				derivedNode, haveDerived = c, true
			}
		}
		if !haveNative || !haveDerived {
			continue
		}
		checked++
		old := before[derivedNode]
		if _, ok := root.RemoveChild(firstNative); !ok {
			t.Fatalf("%s: RemoveChild failed", e.Name())
		}
		_, after := ResolveTopLevelIdentities(root, keep)
		if after[derivedNode] != old {
			shifted++
		}
	}
	if checked == 0 {
		t.Skip("no corpus board has a derived key after a native one")
	}
	if shifted != checked {
		t.Errorf("ResolveTopLevelIdentities stopped being positional (%d of %d shifted): revisit session id ownership", shifted, checked)
	}
}
