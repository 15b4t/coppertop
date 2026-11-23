package kicadpro

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return data
}

// TestByteExactRoundTrip is this package's own T-1 equivalent (blocking,
// per this project's discipline: a byte-exact round-trip test is what
// makes a data-preservation claim testable rather than asserted).
func TestByteExactRoundTrip(t *testing.T) {
	for _, name := range []string{"electric.kicad_pro", "arduino_uno.kicad_pro", "pspice.kicad_pro"} {
		t.Run(name, func(t *testing.T) {
			original := readFixture(t, name)

			doc, err := Parse(original)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got, err := Serialize(doc)
			if err != nil {
				t.Fatalf("Serialize: %v", err)
			}
			if string(got) != string(original) {
				t.Errorf("round trip is not byte-exact for %s (original %d bytes, got %d bytes)", name, len(original), len(got))
			}
		})
	}
}

func TestParseRejectsTrailingContent(t *testing.T) {
	_, err := Parse([]byte(`{"a": 1}garbage`))
	if err == nil {
		t.Error("Parse accepted trailing content after the top-level value")
	}
}

func TestParseRejectsInvalidJSON(t *testing.T) {
	_, err := Parse([]byte(`{not valid json`))
	if err == nil {
		t.Error("Parse accepted invalid JSON")
	}
}

// TestNumberPreservedUntouched confirms the specific mechanism this package
// exists for: a number's exact source text survives Parse->Serialize even
// though Go's default float64 decoding would have collapsed "1.0" to "1"
// (empirically confirmed against a real file before this package was
// written -- see testdata/SOURCES.md).
func TestNumberPreservedUntouched(t *testing.T) {
	original := readFixture(t, "electric.kicad_pro")
	doc, err := Parse(original)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	root, ok := doc.Root.(map[string]any)
	if !ok {
		t.Fatal("root is not a JSON object")
	}
	board, ok := root["board"].(map[string]any)
	if !ok {
		t.Fatal("board is not a JSON object")
	}
	designSettings, ok := board["design_settings"].(map[string]any)
	if !ok {
		t.Fatal("design_settings is not a JSON object")
	}
	defaults, ok := designSettings["defaults"].(map[string]any)
	if !ok {
		t.Fatal("defaults is not a JSON object")
	}
	numVal, ok := defaults["fab_text_size_h"].(json.Number)
	if !ok {
		t.Fatalf("fab_text_size_h is %T, want json.Number", defaults["fab_text_size_h"])
	}
	if numVal.String() != "1.0" {
		t.Errorf("fab_text_size_h = %q, want \"1.0\" (exact source text)", numVal.String())
	}
}

// TestMutationReplacesOnlyTargetedField exercises the shape a future
// mutation (e.g. Phase 2's net-class/design-rules editing) will use: parse,
// replace one leaf value, reserialize, and confirm every other value is
// untouched byte-for-byte (specifically, still the exact original numeric
// text) while the targeted one reflects the new value.
func TestMutationReplacesOnlyTargetedField(t *testing.T) {
	original := readFixture(t, "electric.kicad_pro")
	doc, err := Parse(original)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	root := doc.Root.(map[string]any)
	board := root["board"].(map[string]any)
	designSettings := board["design_settings"].(map[string]any)
	defaults := designSettings["defaults"].(map[string]any)
	defaults["fab_text_size_h"] = json.Number("2.5")

	out, err := Serialize(doc)
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}

	reparsed, err := Parse(out)
	if err != nil {
		t.Fatalf("re-parsing mutated output: %v", err)
	}
	rroot := reparsed.Root.(map[string]any)
	rboard := rroot["board"].(map[string]any)
	rdesign := rboard["design_settings"].(map[string]any)
	rdefaults := rdesign["defaults"].(map[string]any)
	if got := rdefaults["fab_text_size_h"].(json.Number).String(); got != "2.5" {
		t.Errorf("fab_text_size_h after mutation = %q, want 2.5", got)
	}
	// A sibling field, never touched, must still carry its exact original text.
	if got := rdefaults["fab_text_size_v"].(json.Number).String(); got != "1.0" {
		t.Errorf("untouched sibling fab_text_size_v = %q, want unchanged \"1.0\"", got)
	}
}
