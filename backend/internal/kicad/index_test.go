package kicad

import (
	"context"
	"os"
	"path/filepath"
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
