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
		t.Fatal(err)
	}
	var boards, nodes, native, derived int
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".kicad_pcb" {
			continue
		}
		src, err := os.ReadFile(filepath.Join("../../testdata/boards", e.Name()))
		if err != nil {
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

// TestDerivedIdentityStabilityUnderDelete records an OPEN gap (see
// docs/spikes/pre_phase_6_findings.md, pre6-8); it logs, not fails, until
// the gap is fixed. It probes whether a derived-path
// key (ordinal position among root's children) survives deleting an
// EARLIER sibling. The doc comment on ResolveTopLevelIdentities claims
// children are never spliced; DELETE_OBJECT unlinks via RemoveChild, so
// this checks the claim against every corpus board with a derived key.
func TestDerivedIdentityStabilityUnderDelete(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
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
			t.Logf("%s: derived key for a node shifted %q -> %q after deleting an earlier sibling", e.Name(), old, after[derivedNode])
		}
	}
	t.Logf("boards with a derived key after a native one: %d; key shifted on delete: %d", checked, shifted)
}
