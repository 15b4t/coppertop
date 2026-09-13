package overlayspike_test

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad/overlayspike"
)

// boardsDir mirrors internal/kicad/roundtrip_test.go's own corpus path.
// No longer CI-skipped (corrected 2026-09-10, same reasoning as that
// file): .gitignore now carves a small fixture subset back in specifically
// so CI can exercise it -- the per-file os.ReadFile skip below already
// handles a board genuinely not present, same as it always did.
const boardsDir = "../../../testdata/boards"

func loadBoard(t *testing.T, name string) (kicad.Node, string) {
	t.Helper()
	path := boardsDir + "/" + name
	src, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("corpus board %s not present locally: %v", name, err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatalf("ParseAsPCB(%s): %v", name, err)
	}
	return doc.Root(), string(src)
}

// footprintUUIDs returns up to n real footprint identities from root, sorted
// so a test needing "two distinct real footprints" doesn't flake between
// runs on map-iteration order.
func footprintUUIDs(root kicad.Node, n int) []string {
	idx := kicad.BuildIndex(root)
	ids := make([]string, 0, len(idx))
	for id := range idx {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) > n {
		ids = ids[:n]
	}
	return ids
}

// TestEmptyOverlayRoundTrips is a foundational sanity gate: a Serialize with
// no overlay entries at all must reproduce Base's real source bytes exactly
// (this is T-1's own byte-exact discipline, through the new read-only walk).
// If this fails, nothing else this package tests means anything.
func TestEmptyOverlayRoundTrips(t *testing.T) {
	for _, board := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(board, func(t *testing.T) {
			root, src := loadBoard(t, board)
			got := overlayspike.Serialize(overlayspike.Base{Root: root})
			if got != src {
				t.Fatalf("empty-overlay Serialize is not byte-exact for %s (len got=%d want=%d)", board, len(got), len(src))
			}
		})
	}
}

func reversePatches(p []overlayspike.FieldPatch) []overlayspike.FieldPatch {
	out := make([]overlayspike.FieldPatch, len(p))
	for i, v := range p {
		out[len(p)-1-i] = v
	}
	return out
}

func reverseCreates(c []overlayspike.CreatedSubtree) []overlayspike.CreatedSubtree {
	out := make([]overlayspike.CreatedSubtree, len(c))
	for i, v := range c {
		out[len(c)-1-i] = v
	}
	return out
}

// TestCriterion1OrderIndependence is Track 1's Criterion 1 (tmp/planning/
// architecture_and_ai_feature_build_checklist.md): one fixed set of
// concurrent edits (field patches, a tombstone, and created subtrees from
// two simulated actors, at both root depth and nested one level inside an
// existing footprint) applied over one real base, in three different
// orderings -- Overlay-argument order reversed, and each Overlay's own
// Patches/Creates slices reversed -- must serialize to byte-identical
// output. Run against both real format families in the corpus (medium.
// kicad_pcb: pre-8.0, 2-space indent; small.kicad_pcb: 8.0+, tab indent) so
// a pass isn't an artifact of testing only one convention.
func TestCriterion1OrderIndependence(t *testing.T) {
	for _, board := range []string{"small.kicad_pcb", "medium.kicad_pcb"} {
		t.Run(board, func(t *testing.T) {
			root, src := loadBoard(t, board)
			base := overlayspike.Base{Root: root}
			style := kicad.DetectIdentityStyle(root)
			shape := kicad.DetectNodeShape(root)

			fps := footprintUUIDs(root, 2)
			if len(fps) < 2 {
				t.Fatalf("%s: need at least 2 real footprints, found %d", board, len(fps))
			}
			patchTarget, deleteTarget := fps[0], fps[1]

			// Fixed identities and coordinates, captured once: Build is
			// invoked fresh on every Serialize call, and must produce
			// byte-identical content every time for this test to mean
			// anything (a Build that re-randomized its UUID per call would
			// make every Serialize output differ regardless of ordering).
			const via1ID = "11111111-1111-4111-8111-111111111111"
			const via2ID = "22222222-2222-4222-8222-222222222222"
			const via3ID = "33333333-3333-4333-8333-333333333333"
			const textID = "55555555-5555-4555-8555-555555555555"
			const quotedText = `she said "hi" \o/` // exercises escape-sequence coverage

			buildVia := func(id string, x, y float64) func() kicad.Node {
				return func() kicad.Node {
					d := kicad.NewDocument()
					return d.NewVia(x, y, 0.6, 0.3, "F.Cu", "B.Cu", 0, "", false, id, style, shape)
				}
			}
			buildText := func() kicad.Node {
				d := kicad.NewDocument()
				return d.NewText(quotedText, 1, 2, 0, "F.SilkS", 1, 0.15, textID, style, shape)
			}
			// A depth-2 create: a brand new child appended inside an
			// existing, already-identified footprint (not a top-level
			// create), covering the checklist's "created node at [a nesting
			// depth beyond top-level]" requirement.
			buildNestedAttr := func() kicad.Node {
				d := kicad.NewDocument()
				return d.List("", d.Atom("", "attr"), d.Atom(" ", `"through_hole"`))
			}

			overlayA := overlayspike.Overlay{
				Patches: []overlayspike.FieldPatch{
					{Target: overlayspike.NodeIdentity(patchTarget), Head: "at", ArgIndex: 0, Value: 12.7}, // decimal
				},
				Creates: []overlayspike.CreatedSubtree{
					{Parent: overlayspike.RootIdentity, SequencePosition: "actorA-0001", Build: buildVia(via1ID, 10, 20)},
					{Parent: overlayspike.RootIdentity, SequencePosition: "actorA-0002", Build: buildText},
				},
			}
			overlayB := overlayspike.Overlay{
				Patches: []overlayspike.FieldPatch{
					{Target: overlayspike.NodeIdentity(patchTarget), Head: "at", ArgIndex: 1, Value: 5}, // integer (trailing-zero trim)
				},
				Deletes: []overlayspike.Tombstone{
					{Target: overlayspike.NodeIdentity(deleteTarget)},
				},
				Creates: []overlayspike.CreatedSubtree{
					{Parent: overlayspike.RootIdentity, SequencePosition: "actorB-0001", Build: buildVia(via2ID, 30, 40)},
					{Parent: overlayspike.RootIdentity, SequencePosition: "actorB-0002", Build: buildVia(via3ID, 50, 60)},
					{Parent: overlayspike.NodeIdentity(patchTarget), SequencePosition: "actorB-0003", Build: buildNestedAttr},
				},
			}

			out1 := overlayspike.Serialize(base, overlayA, overlayB)
			out2 := overlayspike.Serialize(base, overlayB, overlayA)
			revA := overlayspike.Overlay{
				Patches: reversePatches(overlayA.Patches),
				Creates: reverseCreates(overlayA.Creates),
			}
			revB := overlayspike.Overlay{
				Patches: reversePatches(overlayB.Patches),
				Deletes: overlayB.Deletes,
				Creates: reverseCreates(overlayB.Creates),
			}
			out3 := overlayspike.Serialize(base, revB, revA)

			if out1 != out2 {
				t.Fatalf("%s: Serialize(A,B) != Serialize(B,A) -- Criterion 1 fails on Overlay-argument order", board)
			}
			if out1 != out3 {
				t.Fatalf("%s: Serialize(A,B) != Serialize(reversed B, reversed A) -- Criterion 1 fails on within-Overlay slice order", board)
			}
			if out1 == src {
				t.Fatalf("%s: overlay produced no visible change -- test is not exercising anything", board)
			}
			for _, want := range []string{via1ID, via2ID, via3ID, "12.7", kicad.QuoteString(quotedText), `"through_hole"`} {
				if !strings.Contains(out1, want) {
					t.Errorf("%s: expected output to contain %q", board, want)
				}
			}
			if strings.Contains(out1, deleteTarget) {
				t.Errorf("%s: tombstoned footprint %s still present in output", board, deleteTarget)
			}
		})
	}
}

// TestCriterion2IndentUnitMatchesRealFamily is the part of Criterion 2 this
// spike's own mechanism (detectIndentUnit) actually controls: a created
// top-level node's own outer placement indentation must use whichever real
// convention Base itself already uses -- tab (KiCad 8.0+) or 2-space
// (pre-8.0) -- confirmed against a direct grep of the whole corpus (see
// overlayspike.go's own doc comment on detectIndentUnit), not assumed. This
// checks the via's own outer leading only (where it sits in the tree, e.g.
// "\n\t(via"), not its internal field layout -- that's
// TestCriterion2LineShapeGap's concern, and since Track 4.0 the two now
// legitimately differ on an 8.0+ base (the via itself still opens on one
// "\n\t(via" line, but its own fields no longer follow inline).
func TestCriterion2IndentUnitMatchesRealFamily(t *testing.T) {
	cases := []struct {
		board    string
		wantUnit string
	}{
		{"small.kicad_pcb", "\t"},
		{"medium.kicad_pcb", "  "},
	}
	for _, c := range cases {
		t.Run(c.board, func(t *testing.T) {
			root, _ := loadBoard(t, c.board)
			out := generateOneVia(t, root, 1, 2, "88888888-8888-4888-8888-888888888888")
			wantLeading := "\n" + c.wantUnit
			re := regexp.MustCompile(regexp.QuoteMeta(wantLeading) + `\(via[ \r\n]`)
			if !re.MatchString(out) {
				t.Errorf("%s: created via's leading whitespace does not match this file's own real indent unit %q\noutput snippet around via:\n%s",
					c.board, wantLeading, snippetAround(out, "8888888"))
			}
		})
	}
}

// TestCriterion2LineShapeGap documents a real, honest, and important
// finding this spike's Criterion 2 discipline surfaced: internal/kicad/
// create.go's NewVia/NewSegment are now version-aware (kicad.NodeShape,
// kicad.DetectNodeShape, Track 4.0): via matches medium.kicad_pcb's real
// single-line shape on a pre-8.0 base and small.kicad_pcb's real
// one-field-per-line shape on an 8.0+ base. This test used to document the
// gap (both were unconditionally single-line); now it confirms the fix
// instead. The narrower gap that remains -- gr_line/gr_text/zone, which
// (confirmed directly against real corpus content, e.g. medium.kicad_pcb's
// own gr_line breaking onto a second line right after "(end X Y)" even on
// a pre-8.0/"single-line"-family board) have real internal grouping rules
// beyond a simple single-line/one-field-per-line split -- is not exercised
// here; see internal/kicad/create.go's flatShapeKinds doc comment.
func TestCriterion2LineShapeGap(t *testing.T) {
	// Matches medium.kicad_pcb's own real via lines exactly (see this
	// package's Criterion 2 spike report for the grep this was built from).
	legacySingleLine := regexp.MustCompile(
		`\(via \(at [\d.]+ [\d.]+\) \(size [\d.]+\) \(drill [\d.]+\) \(layers "[^"]+" "[^"]+"\) \(net \d+\) \((?:uuid|tstamp) "?[0-9a-f-]+"?\)\)`)
	// A real via opening on its own line with its fields following on their
	// own indented lines -- the 8.0+ family's own real convention.
	multiLineViaOpen := regexp.MustCompile(`\(via\r?\n`)
	// Matches a real 8.0+ one-field-per-line via body -- each field on its
	// own line, indented one unit deeper than "(via", closing ")" back at
	// "(via"'s own depth (verified against small.kicad_pcb/bitaxeGamma.kicad_pcb).
	multiLineViaFields := regexp.MustCompile(
		`\(via\r?\n\s+\(at [\d.]+ [\d.]+\)\r?\n\s+\(size [\d.]+\)\r?\n\s+\(drill [\d.]+\)\r?\n\s+\(layers "[^"]+" "[^"]+"\)\r?\n\s+\(net \d+\)\r?\n\s+\((?:uuid|tstamp) "?[0-9a-f-]+"?\)\r?\n\s*\)`)

	t.Run("medium.kicad_pcb (pre-8.0, single-line): generated via matches real shape", func(t *testing.T) {
		root, src := loadBoard(t, "medium.kicad_pcb")
		if multiLineViaOpen.MatchString(src) {
			t.Fatalf("test assumption wrong: medium.kicad_pcb's own real vias are multi-line, not single-line")
		}
		out := generateOneVia(t, root, 74.93, 87.884, "77777777-7777-4777-8777-777777777777")
		if !legacySingleLine.MatchString(out) {
			t.Errorf("generated via does not match this family's real single-line shape:\n%s", snippetAround(out, "7777777"))
		}
	})

	t.Run("small.kicad_pcb (8.0+, multi-line): generated via now matches real shape", func(t *testing.T) {
		root, src := loadBoard(t, "small.kicad_pcb")
		if !multiLineViaOpen.MatchString(src) {
			t.Fatalf("test assumption wrong: small.kicad_pcb's own real vias are not multi-line")
		}
		out := generateOneVia(t, root, 74.93, 87.884, "99999999-9999-4999-8999-999999999999")
		if legacySingleLine.MatchString(out) {
			t.Errorf("generated via still matches the legacy single-line shape on an 8.0+ base:\n%s", snippetAround(out, "9999999"))
		}
		if !multiLineViaFields.MatchString(out) {
			t.Errorf("generated via does not match this family's real one-field-per-line shape:\n%s", snippetAround(out, "9999999"))
		}
	})
}

func generateOneVia(t *testing.T, root kicad.Node, x, y float64, identity string) string {
	t.Helper()
	base := overlayspike.Base{Root: root}
	style := kicad.DetectIdentityStyle(root)
	shape := kicad.DetectNodeShape(root)
	return overlayspike.Serialize(base, overlayspike.Overlay{
		Creates: []overlayspike.CreatedSubtree{{
			Parent:           overlayspike.RootIdentity,
			SequencePosition: "0001",
			Build: func() kicad.Node {
				d := kicad.NewDocument()
				return d.NewVia(x, y, 0.8, 0.4, "F.Cu", "B.Cu", 3, "", false, identity, style, shape)
			},
		}},
	})
}

func snippetAround(s, marker string) string {
	i := strings.Index(s, marker)
	if i < 0 {
		return "(marker not found)"
	}
	start := i - 80
	if start < 0 {
		start = 0
	}
	end := i + 80
	if end > len(s) {
		end = len(s)
	}
	return s[start:end]
}
