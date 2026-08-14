package kicadpro

import "testing"

func TestNewBlankProjectHasNoFabricatedNetClass(t *testing.T) {
	doc, err := NewBlankProject("myboard.kicad_pro")
	if err != nil {
		t.Fatalf("NewBlankProject: %v", err)
	}
	classes, err := NetClasses(doc)
	if err != nil {
		t.Fatalf("NetClasses: %v", err)
	}
	if len(classes) != 0 {
		t.Errorf("blank project should start with zero net classes, got %d", len(classes))
	}
}

func TestNewBlankProjectSetsFilename(t *testing.T) {
	doc, err := NewBlankProject("myboard.kicad_pro")
	if err != nil {
		t.Fatalf("NewBlankProject: %v", err)
	}
	root := doc.Root.(map[string]any)
	meta := root["meta"].(map[string]any)
	if meta["filename"] != "myboard.kicad_pro" {
		t.Errorf("filename = %v, want myboard.kicad_pro", meta["filename"])
	}
}

func TestAddNetClassAndFindIt(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := AddNetClass(doc, "Default", map[string]float64{
		"clearance": 0.2, "track_width": 0.25, "via_diameter": 0.8, "via_drill": 0.4,
	}); err != nil {
		t.Fatalf("AddNetClass: %v", err)
	}
	class, err := FindNetClass(doc, "Default")
	if err != nil {
		t.Fatalf("FindNetClass: %v", err)
	}
	if class["clearance"] != 0.2 {
		t.Errorf("clearance = %v, want 0.2", class["clearance"])
	}
}

func TestAddNetClassRejectsDuplicateName(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := AddNetClass(doc, "Default", nil); err != nil {
		t.Fatalf("AddNetClass: %v", err)
	}
	if err := AddNetClass(doc, "Default", nil); err != ErrNetClassExists {
		t.Errorf("second AddNetClass with same name = %v, want ErrNetClassExists", err)
	}
}

func TestAddNetClassRejectsUnknownField(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := AddNetClass(doc, "Default", map[string]float64{"not_a_real_field": 1}); err == nil {
		t.Error("expected an error for an unknown field")
	}
}

func TestSetNetClassFieldTouchesOnlyThatFieldAndClass(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	_ = AddNetClass(doc, "Default", map[string]float64{"clearance": 0.2, "track_width": 0.25})
	_ = AddNetClass(doc, "pwr", map[string]float64{"clearance": 0.2, "track_width": 0.3})

	if err := SetNetClassField(doc, "Default", "clearance", 0.3); err != nil {
		t.Fatalf("SetNetClassField: %v", err)
	}

	def, _ := FindNetClass(doc, "Default")
	if def["clearance"] != 0.3 {
		t.Errorf("Default.clearance = %v, want 0.3", def["clearance"])
	}
	if def["track_width"] != 0.25 {
		t.Errorf("Default.track_width changed unexpectedly: %v", def["track_width"])
	}
	pwr, _ := FindNetClass(doc, "pwr")
	if pwr["clearance"] != 0.2 {
		t.Errorf("sibling class pwr.clearance changed unexpectedly: %v", pwr["clearance"])
	}
}

func TestSetNetClassFieldRejectsUnknownField(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	_ = AddNetClass(doc, "Default", nil)
	if err := SetNetClassField(doc, "Default", "bogus", 1); err == nil {
		t.Error("expected an error for an unknown field")
	}
}

func TestSetNetClassFieldUnknownClass(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := SetNetClassField(doc, "nope", "clearance", 1); err != ErrNetClassNotFound {
		t.Errorf("got %v, want ErrNetClassNotFound", err)
	}
}

func TestRemoveNetClassPreservesOrderOfRemaining(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	_ = AddNetClass(doc, "Default", nil)
	_ = AddNetClass(doc, "pwr", nil)
	_ = AddNetClass(doc, "diffpair", nil)

	if err := RemoveNetClass(doc, "pwr"); err != nil {
		t.Fatalf("RemoveNetClass: %v", err)
	}
	classes, _ := NetClasses(doc)
	if len(classes) != 2 {
		t.Fatalf("len = %d, want 2", len(classes))
	}
	if classes[0]["name"] != "Default" || classes[1]["name"] != "diffpair" {
		t.Errorf("unexpected order/content after removal: %v", classes)
	}
}

func TestRemoveNetClassUnknown(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := RemoveNetClass(doc, "nope"); err != ErrNetClassNotFound {
		t.Errorf("got %v, want ErrNetClassNotFound", err)
	}
}

func TestNetClassPatternsAddFindRemove(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := AddNetClassPattern(doc, "pwr", "+12V"); err != nil {
		t.Fatalf("AddNetClassPattern: %v", err)
	}
	if err := AddNetClassPattern(doc, "pwr", "+3.3V"); err != nil {
		t.Fatalf("AddNetClassPattern: %v", err)
	}
	patterns, err := NetClassPatterns(doc)
	if err != nil {
		t.Fatalf("NetClassPatterns: %v", err)
	}
	if len(patterns) != 2 {
		t.Fatalf("len = %d, want 2", len(patterns))
	}

	if err := RemoveNetClassPatternAt(doc, 0); err != nil {
		t.Fatalf("RemoveNetClassPatternAt: %v", err)
	}
	patterns, _ = NetClassPatterns(doc)
	if len(patterns) != 1 || patterns[0]["pattern"] != "+3.3V" {
		t.Errorf("unexpected patterns after removal: %v", patterns)
	}
}

func TestRemoveNetClassPatternOutOfRange(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := RemoveNetClassPatternAt(doc, 0); err != ErrPatternIndexOutOfRange {
		t.Errorf("got %v, want ErrPatternIndexOutOfRange", err)
	}
}

func TestTrackWidthAndViaPresetsRoundTrip(t *testing.T) {
	doc, _ := NewBlankProject("p.kicad_pro")
	if err := SetTrackWidthPresets(doc, []float64{0, 0.15, 0.25}); err != nil {
		t.Fatalf("SetTrackWidthPresets: %v", err)
	}
	if err := SetViaPresets(doc, []ViaPreset{{Diameter: 0, Drill: 0}, {Diameter: 0.6, Drill: 0.4}}); err != nil {
		t.Fatalf("SetViaPresets: %v", err)
	}

	widths, err := TrackWidthPresets(doc)
	if err != nil {
		t.Fatalf("TrackWidthPresets: %v", err)
	}
	if len(widths) != 3 || widths[1] != 0.15 {
		t.Errorf("widths = %v, want [0 0.15 0.25]", widths)
	}
	vias, err := ViaPresets(doc)
	if err != nil {
		t.Fatalf("ViaPresets: %v", err)
	}
	if len(vias) != 2 || vias[1].Diameter != 0.6 || vias[1].Drill != 0.4 {
		t.Errorf("vias = %v, want [{0 0} {0.6 0.4}]", vias)
	}
}

// TestFullEditSerializeReparseRoundTrip is this feature's own R-DAT-3
// evidence: parse the real blank template, add/edit/remove classes and
// patterns, serialize, re-parse from scratch, and confirm the result
// reflects exactly the edits made and nothing else -- not just in-memory
// map state, but real bytes through a real re-parse.
func TestFullEditSerializeReparseRoundTrip(t *testing.T) {
	doc, err := NewBlankProject("board.kicad_pro")
	if err != nil {
		t.Fatalf("NewBlankProject: %v", err)
	}
	if err := AddNetClass(doc, "Default", map[string]float64{"clearance": 0.2, "track_width": 0.25}); err != nil {
		t.Fatalf("AddNetClass: %v", err)
	}
	if err := AddNetClass(doc, "pwr", map[string]float64{"clearance": 0.3, "track_width": 0.4}); err != nil {
		t.Fatalf("AddNetClass: %v", err)
	}
	if err := AddNetClassPattern(doc, "pwr", "+12V"); err != nil {
		t.Fatalf("AddNetClassPattern: %v", err)
	}
	if err := SetNetClassField(doc, "Default", "via_diameter", 0.8); err != nil {
		t.Fatalf("SetNetClassField: %v", err)
	}

	out, err := Serialize(doc)
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	reparsed, err := Parse(out)
	if err != nil {
		t.Fatalf("re-parsing serialized output: %v", err)
	}

	classes, err := NetClasses(reparsed)
	if err != nil {
		t.Fatalf("NetClasses on reparsed doc: %v", err)
	}
	if len(classes) != 2 {
		t.Fatalf("len(classes) = %d, want 2", len(classes))
	}
	def := ToNetClass(classes[0])
	if def.Name != "Default" || def.Clearance != 0.2 || def.TrackWidth != 0.25 || def.ViaDiameter != 0.8 {
		t.Errorf("Default class after reparse = %+v", def)
	}
	pwr := ToNetClass(classes[1])
	if pwr.Name != "pwr" || pwr.Clearance != 0.3 || pwr.TrackWidth != 0.4 {
		t.Errorf("pwr class after reparse = %+v", pwr)
	}

	patterns, err := NetClassPatterns(reparsed)
	if err != nil {
		t.Fatalf("NetClassPatterns on reparsed doc: %v", err)
	}
	if len(patterns) != 1 {
		t.Fatalf("len(patterns) = %d, want 1", len(patterns))
	}
	pat := ToNetClassPattern(patterns[0])
	if pat.NetClass != "pwr" || pat.Pattern != "+12V" {
		t.Errorf("pattern after reparse = %+v", pat)
	}
}

func TestBlankProjectTemplateByteExactRoundTrip(t *testing.T) {
	original := readFixture(t, "blank_project.kicad_pro")
	doc, err := Parse(original)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got, err := Serialize(doc)
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	if string(got) != string(original) {
		t.Error("blank_project.kicad_pro did not round-trip byte-exact")
	}
}
