package footprintlib

import (
	"strings"
	"testing"
)

func mustLoad(t *testing.T) *Library {
	t.Helper()
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestSearch_0805MatchesRealFootprintsAcrossLibraries(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("0805")
	if len(results) == 0 {
		t.Fatal("expected results for \"0805\"")
	}
	libs := map[string]bool{}
	for _, r := range results {
		// "0805" may legitimately appear in the name (e.g. R_0805_2012Metric)
		// or, verified against a real file (LED_RGB_Wuerth_150080M153000.kicad_mod,
		// whose (descr ...) and (tags ...) both mention "0805" even though its
		// name doesn't), in the description or tags instead.
		hit := strings.Contains(strings.ToLower(r.Name), "0805") ||
			strings.Contains(strings.ToLower(r.Description), "0805")
		for _, tag := range r.Tags {
			if strings.Contains(strings.ToLower(tag), "0805") {
				hit = true
			}
		}
		if !hit {
			t.Errorf("result %s doesn't contain \"0805\" in name, tags, or description", r.ID)
		}
		libs[r.Library] = true
	}
	if !libs["Resistor_SMD"] {
		t.Error("expected at least one Resistor_SMD result for \"0805\"")
	}
	t.Logf("\"0805\" matched %d real footprints across libraries: %v", len(results), keys(libs))
}

func TestSearch_ResistorKeywordMatchesTags(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("resistor")
	if len(results) == 0 {
		t.Fatal("expected results for \"resistor\"")
	}
	sawResistorLib := false
	for _, r := range results {
		if r.Library == "Resistor_SMD" {
			sawResistorLib = true
		}
	}
	if !sawResistorLib {
		t.Error("expected Resistor_SMD results when searching \"resistor\" (its real (tags \"resistor\") node)")
	}
	// Top result should be relevant, not something unrelated -- e.g. its
	// name, library, or tags should actually mention "resistor".
	top := results[0]
	relevant := strings.Contains(strings.ToLower(top.Name), "resistor") ||
		strings.Contains(strings.ToLower(top.Library), "resistor")
	for _, tag := range top.Tags {
		if strings.Contains(strings.ToLower(tag), "resistor") {
			relevant = true
		}
	}
	if !relevant {
		t.Errorf("top result for \"resistor\" looks irrelevant: %+v", top)
	}
}

func TestSearch_MultiTermIsAND(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("resistor 0805")
	if len(results) == 0 {
		t.Fatal("expected results for \"resistor 0805\"")
	}
	for _, r := range results {
		nameHas0805 := strings.Contains(strings.ToLower(r.Name), "0805")
		tagHasResistor := false
		for _, tag := range r.Tags {
			if strings.Contains(strings.ToLower(tag), "resistor") {
				tagHasResistor = true
			}
		}
		if !nameHas0805 {
			t.Errorf("multi-term AND violated: %s doesn't match \"0805\"", r.ID)
		}
		if !tagHasResistor && !strings.Contains(strings.ToLower(r.Library), "resistor") {
			t.Errorf("multi-term AND violated: %s doesn't match \"resistor\"", r.ID)
		}
	}
}

func TestSearch_FieldQualifiedLibrary(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("lib:Connector_PinHeader_2.54mm")
	if len(results) == 0 {
		t.Fatal("expected results for a lib:-qualified query")
	}
	for _, r := range results {
		if r.Library != "Connector_PinHeader_2.54mm" {
			t.Fatalf("field-qualified search returned a non-matching library: %s", r.ID)
		}
	}
}

func TestSearch_FieldQualifiedAttr(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("attr:through_hole")
	if len(results) == 0 {
		t.Fatal("expected results for attr:through_hole (real pin headers carry this)")
	}
	for _, r := range results {
		found := false
		for _, a := range r.Attrs {
			if a == "through_hole" {
				found = true
			}
		}
		if !found {
			t.Fatalf("attr:through_hole matched a footprint without that attr: %s (%v)", r.ID, r.Attrs)
		}
	}
}

func TestSearch_NoMatchReturnsEmptyNotError(t *testing.T) {
	lib := mustLoad(t)
	results := lib.Search("zzz_definitely_not_a_real_footprint_query_zzz")
	if len(results) != 0 {
		t.Fatalf("expected no matches, got %d", len(results))
	}
}

func TestSearch_EmptyQueryReturnsNothing(t *testing.T) {
	lib := mustLoad(t)
	if results := lib.Search(""); results != nil {
		t.Fatalf("expected nil for an empty query, got %d results", len(results))
	}
	if results := lib.Search("   "); results != nil {
		t.Fatalf("expected nil for a whitespace-only query, got %d results", len(results))
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
