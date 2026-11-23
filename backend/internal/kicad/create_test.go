package kicad

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
)

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestNewDeterministicUUID_SameInputsSameOutput is the property the whole
// fix (internal/session/create_footprint.go's restyleSubElementIdentities)
// depends on: replaying the same CREATE_FOOTPRINT must regenerate the same
// sub-element UUIDs, which only holds if this function is a pure function
// of its inputs.
func TestNewDeterministicUUID_SameInputsSameOutput(t *testing.T) {
	a := NewDeterministicUUID("8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001", 3)
	b := NewDeterministicUUID("8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001", 3)
	if a != b {
		t.Fatalf("same (parent, index) produced different UUIDs: %q vs %q", a, b)
	}
	if !uuidShape.MatchString(a) {
		t.Errorf("output %q does not look like a real UUID (version 5, variant 10xx)", a)
	}
}

// TestNewDeterministicUUID_DifferentInputsDifferentOutput guards the other
// half of UUID-is-identity (docs/architecture/session-and-protocol.md's "The
// object model: UUID is identity, `ref` is a label"): two placements of the same
// footprint must not share a sub-element identity (different parent), and
// neither may two sub-elements within the same footprint (different
// index) -- both already covered at the session level
// (TestCreateFootprintAssignsFreshSubElementIdentities), this is the
// narrower unit that isolates the property in this function alone.
func TestNewDeterministicUUID_DifferentInputsDifferentOutput(t *testing.T) {
	base := NewDeterministicUUID("8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001", 0)
	if other := NewDeterministicUUID("8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001", 1); other == base {
		t.Error("different index produced the same UUID as index 0")
	}
	if other := NewDeterministicUUID("a1111111-ea3d-4b1f-9a2c-77b0c1d9e001", 0); other == base {
		t.Error("different parent produced the same UUID as the original parent")
	}
}

func parseCorpusBoard(t *testing.T, filename string) *Document {
	t.Helper()
	src, err := os.ReadFile("../../testdata/boards/" + filename)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", filename, err)
	}
	doc, err := ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return doc
}

// TestCreateSegmentThenDeleteRoundTripsToOriginal is S2-2's blocking
// guarantee for the new object types this phase introduces: appending a
// segment, then removing that exact node, reproduces the original file
// byte-for-byte -- the surrounding tree is genuinely untouched, not just
// "close."
func TestCreateSegmentThenDeleteRoundTripsToOriginal(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	original := Serialize(doc)
	style := DetectIdentityStyle(doc.Root())
	shape := DetectNodeShape(doc.Root())

	seg := doc.NewSegment(10, 20, 30, 40, 0.25, "F.Cu", 1, "", false, NewUUID(), style, shape)
	AppendTopLevel(doc.Root(), seg)

	mutated := Serialize(doc)
	if mutated == original {
		t.Fatal("Serialize after AppendChild is identical to the original -- the new node was not written")
	}

	index, ok := RemoveChild(doc.Root(), seg)
	if !ok {
		t.Fatal("RemoveChild did not find the just-appended segment")
	}
	if index != doc.Root().NumChildren() {
		t.Errorf("RemoveChild index = %d, want %d (appended as the last child)", index, doc.Root().NumChildren())
	}

	restored := Serialize(doc)
	if restored != original {
		t.Errorf("create-then-delete did not round-trip to the original (len %d vs %d)", len(restored), len(original))
	}
}

// TestCreateSegmentDiffTouchesOnlyTheNewNode is T-2's shape for object
// creation: the serialized output before the closing paren is exactly the
// original's content, with only the new node's own text inserted -- not a
// reformatted rest-of-file.
func TestCreateSegmentDiffTouchesOnlyTheNewNode(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	original := Serialize(doc)
	// original ends with the root's ")" followed by doc.Trailing (e.g. a
	// final newline) -- strip that suffix first so the prefix comparison
	// below lines up on the root's closing paren itself, not whatever
	// comes after it.
	originalUpToRootClose := strings.TrimSuffix(original, doc.Trailing())
	if !strings.HasSuffix(originalUpToRootClose, ")") {
		t.Fatalf("original file does not end with ')' once doc.Trailing (%q) is stripped", doc.Trailing())
	}
	originalBeforeRootClose := strings.TrimSuffix(originalUpToRootClose, ")")

	style := DetectIdentityStyle(doc.Root())
	shape := DetectNodeShape(doc.Root())
	seg := doc.NewSegment(10, 20, 30, 40, 0.25, "F.Cu", 1, "", false, "11111111-1111-1111-1111-111111111111", style, shape)
	AppendTopLevel(doc.Root(), seg)
	mutated := Serialize(doc)

	if !strings.HasPrefix(mutated, originalBeforeRootClose) {
		t.Fatalf("mutated output does not extend the original as a prefix up to the root's closing paren")
	}
	newTail := strings.TrimPrefix(mutated, originalBeforeRootClose)
	if !strings.Contains(newTail, "(segment") || !strings.Contains(newTail, "11111111-1111-1111-1111-111111111111") {
		t.Errorf("new tail does not contain the expected new segment: %q", newTail)
	}
}

// TestNewSegmentUsesDocumentsOwnIdentityConvention confirms new nodes match
// the surrounding file rather than a hardcoded convention: medium.kicad_pcb
// (KiCad 7-era) uses bare (tstamp ID), small.kicad_pcb (KiCad 9) uses quoted
// (uuid "ID").
func TestNewSegmentUsesDocumentsOwnIdentityConvention(t *testing.T) {
	tests := []struct {
		file      string
		wantField string
		wantQuote bool
	}{
		{"medium.kicad_pcb", "tstamp", false},
		{"small.kicad_pcb", "uuid", true},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			doc := parseCorpusBoard(t, tt.file)
			style := DetectIdentityStyle(doc.Root())
			shape := DetectNodeShape(doc.Root())
			if style.FieldName != tt.wantField || style.Quoted != tt.wantQuote {
				t.Errorf("DetectIdentityStyle(%s) = %+v, want field=%s quoted=%v", tt.file, style, tt.wantField, tt.wantQuote)
			}

			id := NewUUID()
			seg := doc.NewSegment(1, 2, 3, 4, 0.2, "F.Cu", 1, "", false, id, style, shape)
			serialized := SerializeNode(seg)
			if tt.wantQuote && !strings.Contains(serialized, `"`+id+`"`) {
				t.Errorf("expected quoted identity %q in %s", id, serialized)
			}
			if !tt.wantQuote && !strings.Contains(serialized, " "+id+")") {
				t.Errorf("expected bare identity %q in %s", id, serialized)
			}
		})
	}
}

func TestNewSegmentIsIndexedByIdentity(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	style := DetectIdentityStyle(doc.Root())
	shape := DetectNodeShape(doc.Root())
	id := NewUUID()
	seg := doc.NewSegment(1, 2, 3, 4, 0.2, "F.Cu", 1, "", false, id, style, shape)
	AppendTopLevel(doc.Root(), seg)

	idx := BuildFullIndex(doc.Root())
	got, ok := idx[id]
	if !ok || got != seg {
		t.Errorf("BuildFullIndex did not index the new segment by its identity")
	}
}

// TestBuildFullIndexIndexesPreExistingZonesAndGraphics confirms the real
// completeness gap fullyIndexedTopLevelKinds' own doc comment used to flag
// is actually fixed: a zone/gr_line/gr_text that already existed in an
// *uploaded* board (medium.kicad_pcb has 89 real filled zones and many
// real gr_line/gr_text nodes, not ones this session created) must be
// indexed by BuildFullIndex, the same way session.New's Index is built --
// otherwise DELETE_OBJECT/EDIT_OBJECT against a pre-existing zone/graphic/
// text would fail with ErrUnknownTarget despite CREATE_ZONE/CREATE_GRAPHIC/
// CREATE_TEXT existing.
func TestBuildFullIndexIndexesPreExistingZonesAndGraphics(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	idx := BuildFullIndex(doc.Root())

	foundKinds := map[string]bool{}
	for _, n := range idx {
		foundKinds[n.Head()] = true
	}
	for _, kind := range []string{"zone", "gr_line", "gr_text"} {
		if !foundKinds[kind] {
			t.Errorf("BuildFullIndex against medium.kicad_pcb has no indexed %q node, want at least one (this corpus board has real ones)", kind)
		}
	}
}

func TestNewViaRoundTripsAfterDelete(t *testing.T) {
	doc := parseCorpusBoard(t, "medium.kicad_pcb")
	original := Serialize(doc)
	style := DetectIdentityStyle(doc.Root())
	shape := DetectNodeShape(doc.Root())

	via := doc.NewVia(50, 60, 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, NewUUID(), style, shape)
	AppendTopLevel(doc.Root(), via)
	withVia := Serialize(doc)
	if withVia == original {
		t.Fatal("Serialize after appending a via is identical to the original")
	}

	index, ok := RemoveChild(doc.Root(), via)
	if !ok {
		t.Fatal("RemoveChild did not find the appended via")
	}
	InsertChildAt(doc.Root(), via, index)
	if got := Serialize(doc); got != withVia {
		t.Error("re-inserting after removal does not reproduce the with-via state exactly (undo of undo)")
	}
	// Remove again to confirm round trip to the true original.
	if _, ok := RemoveChild(doc.Root(), via); !ok {
		t.Fatal("RemoveChild (second time) did not find the re-inserted via")
	}
	if restored := Serialize(doc); restored != original {
		t.Error("create-insert-remove-reinsert-remove did not round-trip to the original")
	}
}
