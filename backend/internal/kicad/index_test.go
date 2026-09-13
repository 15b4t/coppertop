package kicad

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFootprintLockedSyntheticForms checks both real KiCad representations
// of a locked footprint (see FootprintLocked's doc comment): the (locked
// yes) child list, and the bare "locked" header atom. Also checks the
// common case -- no attribute at all -- reports unlocked.
func TestFootprintLockedSyntheticForms(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "KiCad 9 list form",
			src: `(kicad_pcb (footprint "MountingHole" (locked yes) (layer "F.Cu")
				(uuid "11111111-1111-1111-1111-111111111111") (at 0 0)))`,
			want: true,
		},
		{
			name: "20221018-era bare atom form",
			src: `(kicad_pcb (footprint "otter:LFCSP" locked (layer "F.Cu")
				(tstamp 00000000-0000-0000-0000-000000000001) (at 0 0)))`,
			want: true,
		},
		{
			name: "no locked attribute at all",
			src: `(kicad_pcb (footprint "R_0402" (layer "F.Cu")
				(uuid "11111111-1111-1111-1111-111111111111") (at 0 0)))`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := ParseAsPCB(context.Background(), tt.src)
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
			if got := FootprintLocked(fp); got != tt.want {
				t.Errorf("FootprintLocked() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestFootprintLockedRealCorpus checks FootprintLocked against real,
// verified footprints in both corpus boards (backend/testdata/boards/
// SOURCES.md): small.kicad_pcb has four real (locked yes) mounting holes
// (KiCad 9 form); medium.kicad_pcb has a real bare-atom-locked footprint
// (the 20221018-era form). Each file also checks one real, ordinarily
// unlocked footprint reports false.
func TestFootprintLockedRealCorpus(t *testing.T) {
	tests := []struct {
		board  string
		uuid   string
		locked bool
	}{
		{"small.kicad_pcb", "00000000-0000-0000-0000-00005e42be82", true},   // (locked yes)
		{"small.kicad_pcb", "00000000-0000-0000-0000-00005e42c123", true},   // (locked yes)
		{"small.kicad_pcb", "00000000-0000-0000-0000-00005e42c43d", true},   // (locked yes)
		{"small.kicad_pcb", "28795e20-0c7d-4814-a7dc-6ebac761ebe0", true},   // (locked yes)
		{"small.kicad_pcb", "00000000-0000-0000-0000-00005e421b40", false},  // ordinary R_1206
		{"medium.kicad_pcb", "00000000-0000-0000-0000-00005fb21dcf", true},  // bare "locked" atom
		{"medium.kicad_pcb", "00000000-0000-0000-0000-00005fb219fb", false}, // ordinary R_0402
	}

	docs := map[string]*Document{}
	for _, tt := range tests {
		doc, ok := docs[tt.board]
		if !ok {
			path := filepath.Join("../../testdata/boards", tt.board)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Skipf("corpus file not present: %v", err)
			}
			doc, err = ParseAsPCB(context.Background(), string(src))
			if err != nil {
				t.Fatal(err)
			}
			docs[tt.board] = doc
		}

		idx := BuildIndex(doc.Root())
		fp, ok := idx[tt.uuid]
		if !ok {
			t.Fatalf("%s: footprint %s not found", tt.board, tt.uuid)
		}
		if got := FootprintLocked(fp); got != tt.locked {
			t.Errorf("%s: FootprintLocked(%s) = %v, want %v", tt.board, tt.uuid, got, tt.locked)
		}
	}
}

// TestBuildFullIndexDerivedPathForMissingIdentity is the regression test
// for docs/architecture.md Part III §3.3's previously-open question:
// filmscanner.kicad_pcb (real, MIT-licensed, testdata/boards/SOURCES.md)
// has real footprint and gr_text nodes with neither (uuid ...) nor
// (tstamp ...). Before ResolveTopLevelIdentities's derived-path fallback,
// BuildFullIndex silently omitted these nodes entirely -- untargetable by
// MOVE_COMPONENT/DELETE_OBJECT/EDIT_OBJECT. Every one of them must now be
// present in the index under some key.
func TestBuildFullIndexDerivedPathForMissingIdentity(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("../../testdata/boards", "filmscanner.kicad_pcb"))
	if err != nil {
		t.Skipf("corpus file not present: %v", err)
	}
	doc, err := ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Root()

	var candidates []Node
	for c := range root.Children() {
		if c.Kind() != KindList {
			continue
		}
		switch c.Head() {
		case "footprint", "gr_text":
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		t.Fatal("filmscanner.kicad_pcb has no footprint/gr_text nodes -- test found nothing to check")
	}

	idx := BuildFullIndex(root)
	_, byNode := ResolveTopLevelIdentities(root, func(n Node) bool {
		return n.Kind() == KindList && fullyIndexedTopLevelKinds[n.Head()]
	})

	seen := map[string]bool{}
	for _, c := range candidates {
		if NodeIdentity(c) != "" {
			t.Fatalf("test fixture assumption broken: a %q node in filmscanner.kicad_pcb now has a native identity", c.Head())
		}
		id, ok := byNode[c]
		if !ok || id == "" {
			t.Errorf("a real %q node with no native identity got no derived-path fallback", c.Head())
			continue
		}
		if !strings.HasPrefix(id, topLevelPathPrefix) {
			t.Errorf("derived id %q for a no-identity %q node doesn't carry the sentinel prefix", id, c.Head())
		}
		if seen[id] {
			t.Errorf("derived id %q assigned to more than one node", id)
		}
		seen[id] = true
		if got, ok := idx[id]; !ok || got != c {
			t.Errorf("BuildFullIndex[%q] does not resolve back to the node ResolveTopLevelIdentities assigned it", id)
		}
	}
}

// TestBuildFullIndexDerivedPathForAmbiguousIdentity is the regression test
// for a second, distinct real-world identity gap: blemoisture.kicad_pcb
// (real, pre-KiCad-6 `(version 20160815)` export, testdata/boards/
// SOURCES.md) has three separate real (zone ...) nodes sharing the
// literal legacy placeholder (tstamp 0) -- a genuine identity collision,
// not synthetic. Before the fallback, BuildFullIndex silently aliased all
// three to whichever was walked last; now every zone in the file
// (colliding or not) must resolve to its own distinct index entry.
func TestBuildFullIndexDerivedPathForAmbiguousIdentity(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("../../testdata/boards", "blemoisture.kicad_pcb"))
	if err != nil {
		t.Skipf("corpus file not present: %v", err)
	}
	doc, err := ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Root()

	var zones []Node
	nativeCounts := map[string]int{}
	for c := range root.Children() {
		if c.Kind() != KindList || c.Head() != "zone" {
			continue
		}
		zones = append(zones, c)
		if id := NodeIdentity(c); id != "" {
			nativeCounts[id]++
		}
	}
	if len(zones) < 2 {
		t.Fatal("blemoisture.kicad_pcb doesn't have enough zone nodes to check a collision -- test found nothing")
	}
	hasCollision := false
	for _, n := range nativeCounts {
		if n > 1 {
			hasCollision = true
		}
	}
	if !hasCollision {
		t.Fatal("test fixture assumption broken: expected a real tstamp collision among blemoisture.kicad_pcb's zones, found none")
	}

	idx := BuildFullIndex(root)
	_, byNode := ResolveTopLevelIdentities(root, func(n Node) bool {
		return n.Kind() == KindList && fullyIndexedTopLevelKinds[n.Head()]
	})

	seen := map[string]bool{}
	for _, z := range zones {
		id, ok := byNode[z]
		if !ok || id == "" {
			t.Errorf("a real zone node got no resolved identity at all")
			continue
		}
		if seen[id] {
			t.Errorf("two distinct zone nodes resolved to the same identity %q -- the collision this test exists to catch", id)
		}
		seen[id] = true
		if got, ok := idx[id]; !ok || got != z {
			t.Errorf("BuildFullIndex[%q] does not resolve back to the zone ResolveTopLevelIdentities assigned it", id)
		}
	}
	if len(seen) != len(zones) {
		t.Errorf("got %d distinct resolved identities for %d real zone nodes", len(seen), len(zones))
	}
}
