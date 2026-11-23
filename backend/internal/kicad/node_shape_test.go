package kicad

import (
	"os"
	"strings"
	"testing"
)

// TestDetectNodeShapeAcrossCorpus is Track 4.0's own corpus sweep (the
// checklist's own "diff a generated line against a real line of the same
// node kind pulled from the corpus" discipline, Track 1's Criterion 2):
// for every board in the full local corpus that has a real via or segment,
// confirm DetectNodeShape's Multiline flag matches that board's own real
// content, and confirm a freshly generated via's field leading is
// byte-identical to the leading a real via/segment in that same board
// actually uses -- never a hardcoded assumption about which boards are
// "the" single-line or multi-line family.
func TestDetectNodeShapeAcrossCorpus(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading testdata/boards: %v", err)
	}

	checked := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".kicad_pcb") {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			doc := parseCorpusBoard(t, name)
			root := doc.Root()

			var realNode Node
			for c := range root.Children() {
				if c.Kind() == KindList && (c.Head() == "via" || c.Head() == "segment") {
					realNode = c
					break
				}
			}
			if realNode.IsNil() {
				t.Skip("no real top-level via or segment in this board")
			}
			wantFieldLeading := realNode.ChildAt(1).Leading()
			wantMultiline := strings.HasPrefix(wantFieldLeading, "\n")

			shape := DetectNodeShape(root)
			if shape.Multiline != wantMultiline {
				t.Errorf("DetectNodeShape(%s).Multiline = %v, want %v (this board's own real via/segment)", name, shape.Multiline, wantMultiline)
			}

			style := DetectIdentityStyle(root)
			via := doc.NewVia(1, 2, 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, NewUUID(), style, shape)
			if got := via.ChildAt(1).Leading(); got != wantFieldLeading {
				t.Errorf("%s: generated via's field leading = %q, want %q (this board's own real via/segment field leading)", name, got, wantFieldLeading)
			}
			checked++
		})
	}
	if checked == 0 {
		t.Fatal("no corpus board had a real via or segment to check against -- test found nothing")
	}
}
