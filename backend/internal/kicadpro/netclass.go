package kicadpro

// This file implements net-class and design-rules "model" editing
// (docs/history/plan/phase_02.md §2.2: "net classes and design rules editing (the
// rules *model* -- the live *enforcement* of those rules against a moving
// trace head is Phase 7)"). Every helper here follows kicadpro_test.go's
// TestMutationReplacesOnlyTargetedField discipline: a targeted edit sets
// exactly the field(s) it means to change on the existing map[string]any
// node, in place, so every untouched sibling field (and untouched sibling
// class/pattern) keeps its exact original json.Number source text through
// Serialize (R-DAT-3: a mutation touches only the affected nodes).

import (
	"encoding/json"
	"errors"
	"fmt"
)

var (
	// ErrNetClassNotFound is returned when a named net class doesn't exist.
	ErrNetClassNotFound = errors.New("kicadpro: net class not found")
	// ErrNetClassExists is returned when adding a net class whose name is already taken.
	ErrNetClassExists = errors.New("kicadpro: net class already exists")
	// ErrNetClassFieldUnknown is returned when editing a field this package doesn't recognize.
	ErrNetClassFieldUnknown = errors.New("kicadpro: unknown net class field")
	// ErrPatternIndexOutOfRange is returned when a netclass_patterns index is out of bounds.
	ErrPatternIndexOutOfRange = errors.New("kicadpro: net class pattern index out of range")
)

// netClassNumericFields is the set of net_settings.classes[] leaves this
// platform's editor understands, verified against real corpus .kicad_pro
// files (testdata/SOURCES.md). Fields not in this set (pcb_color,
// schematic_color, line_style, and any future KiCad addition) are preserved
// untouched -- this package never reconstructs a class's map wholesale.
var netClassNumericFields = map[string]bool{
	"clearance": true, "track_width": true, "via_diameter": true, "via_drill": true,
	"microvia_diameter": true, "microvia_drill": true,
	"diff_pair_width": true, "diff_pair_gap": true, "diff_pair_via_gap": true,
	"bus_width": true, "wire_width": true,
}

func rootObject(doc *Document) (map[string]any, error) {
	root, ok := doc.Root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: root is not an object")
	}
	return root, nil
}

func netSettings(doc *Document) (map[string]any, error) {
	root, err := rootObject(doc)
	if err != nil {
		return nil, err
	}
	ns, ok := root["net_settings"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: net_settings missing or not an object")
	}
	return ns, nil
}

func designSettings(doc *Document) (map[string]any, error) {
	root, err := rootObject(doc)
	if err != nil {
		return nil, err
	}
	board, ok := root["board"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: board missing or not an object")
	}
	ds, ok := board["design_settings"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: board.design_settings missing or not an object")
	}
	return ds, nil
}

func asObjectList(v any) []map[string]any {
	raw, _ := v.([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// NetClasses returns net_settings.classes, in file order, as maps sharing
// doc's own backing storage -- mutating a returned map mutates doc.
func NetClasses(doc *Document) ([]map[string]any, error) {
	ns, err := netSettings(doc)
	if err != nil {
		return nil, err
	}
	return asObjectList(ns["classes"]), nil
}

// FindNetClass returns the named class's live map, or ErrNetClassNotFound.
func FindNetClass(doc *Document, name string) (map[string]any, error) {
	classes, err := NetClasses(doc)
	if err != nil {
		return nil, err
	}
	for _, c := range classes {
		if n, _ := c["name"].(string); n == name {
			return c, nil
		}
	}
	return nil, ErrNetClassNotFound
}

// AddNetClass appends a brand-new class (all fields supplied by the
// caller -- this package never invents values, see blank.go/SOURCES.md on
// why "Default" isn't fabricated) to net_settings.classes.
func AddNetClass(doc *Document, name string, fields map[string]float64) error {
	if name == "" {
		return fmt.Errorf("kicadpro: net class name must not be empty")
	}
	ns, err := netSettings(doc)
	if err != nil {
		return err
	}
	if _, err := FindNetClass(doc, name); err == nil {
		return ErrNetClassExists
	}
	class := map[string]any{"name": name}
	for field, value := range fields {
		if !netClassNumericFields[field] {
			return fmt.Errorf("%w: %q", ErrNetClassFieldUnknown, field)
		}
		class[field] = value
	}
	raw, _ := ns["classes"].([]any)
	ns["classes"] = append(raw, any(class))
	return nil
}

// SetNetClassField edits exactly one numeric field of an existing class in
// place, leaving its position and every other field (known or not)
// untouched.
func SetNetClassField(doc *Document, name, field string, value float64) error {
	if !netClassNumericFields[field] {
		return fmt.Errorf("%w: %q", ErrNetClassFieldUnknown, field)
	}
	class, err := FindNetClass(doc, name)
	if err != nil {
		return err
	}
	class[field] = value
	return nil
}

// RemoveNetClass deletes the named class from net_settings.classes.
func RemoveNetClass(doc *Document, name string) error {
	ns, err := netSettings(doc)
	if err != nil {
		return err
	}
	raw, _ := ns["classes"].([]any)
	out := make([]any, 0, len(raw))
	found := false
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			if n, _ := m["name"].(string); n == name {
				found = true
				continue
			}
		}
		out = append(out, item)
	}
	if !found {
		return ErrNetClassNotFound
	}
	ns["classes"] = out
	return nil
}

// NetClassPatterns returns net_settings.netclass_patterns (real shape:
// {"netclass": "...", "pattern": "..."} pairs matching a net name against a
// class -- verified against 21 real pattern entries across this machine's
// installed KiCad demos/templates, no extra keys ever present).
func NetClassPatterns(doc *Document) ([]map[string]any, error) {
	ns, err := netSettings(doc)
	if err != nil {
		return nil, err
	}
	return asObjectList(ns["netclass_patterns"]), nil
}

// AddNetClassPattern appends one pattern entry.
func AddNetClassPattern(doc *Document, netclass, pattern string) error {
	if netclass == "" || pattern == "" {
		return fmt.Errorf("kicadpro: pattern requires both netclass and pattern")
	}
	ns, err := netSettings(doc)
	if err != nil {
		return err
	}
	raw, _ := ns["netclass_patterns"].([]any)
	ns["netclass_patterns"] = append(raw, any(map[string]any{"netclass": netclass, "pattern": pattern}))
	return nil
}

// RemoveNetClassPatternAt deletes the pattern at index (patterns carry no
// identity of their own beyond position, matching real KiCad's own "Net
// Classes" grid, which is index-addressed within a session).
func RemoveNetClassPatternAt(doc *Document, index int) error {
	ns, err := netSettings(doc)
	if err != nil {
		return err
	}
	raw, _ := ns["netclass_patterns"].([]any)
	if index < 0 || index >= len(raw) {
		return ErrPatternIndexOutOfRange
	}
	out := make([]any, 0, len(raw)-1)
	out = append(out, raw[:index]...)
	out = append(out, raw[index+1:]...)
	ns["netclass_patterns"] = out
	return nil
}

// TrackWidthPresets returns board.design_settings.track_widths -- an
// anonymous, positional list (KiCad's own "quick width" dropdown presets;
// 0.0 is real KiCad's own sentinel for "use the net class default",
// verified present as the first entry in every populated real fixture
// checked). Edited as a whole list (SetTrackWidthPresets), matching how
// KiCad's own Board Setup dialog saves this grid as one unit.
func TrackWidthPresets(doc *Document) ([]float64, error) {
	ds, err := designSettings(doc)
	if err != nil {
		return nil, err
	}
	raw, _ := ds["track_widths"].([]any)
	out := make([]float64, 0, len(raw))
	for _, v := range raw {
		f, ok := numberOf(v)
		if !ok {
			return nil, fmt.Errorf("kicadpro: track_widths contains a non-numeric entry")
		}
		out = append(out, f)
	}
	return out, nil
}

// SetTrackWidthPresets replaces the whole list.
func SetTrackWidthPresets(doc *Document, values []float64) error {
	ds, err := designSettings(doc)
	if err != nil {
		return err
	}
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	ds["track_widths"] = out
	return nil
}

// ViaPreset mirrors a real board.design_settings.via_dimensions[] entry.
type ViaPreset struct {
	Diameter float64 `json:"diameter"`
	Drill    float64 `json:"drill"`
}

// ViaPresets returns board.design_settings.via_dimensions.
func ViaPresets(doc *Document) ([]ViaPreset, error) {
	ds, err := designSettings(doc)
	if err != nil {
		return nil, err
	}
	raw, _ := ds["via_dimensions"].([]any)
	out := make([]ViaPreset, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("kicadpro: via_dimensions contains a non-object entry")
		}
		diameter, ok1 := numberOf(m["diameter"])
		drill, ok2 := numberOf(m["drill"])
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("kicadpro: via_dimensions entry missing diameter/drill")
		}
		out = append(out, ViaPreset{Diameter: diameter, Drill: drill})
	}
	return out, nil
}

// SetViaPresets replaces the whole list.
func SetViaPresets(doc *Document, values []ViaPreset) error {
	ds, err := designSettings(doc)
	if err != nil {
		return err
	}
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = map[string]any{"diameter": v.Diameter, "drill": v.Drill}
	}
	ds["via_dimensions"] = out
	return nil
}

// numberOf accepts either a freshly-Parsed json.Number or a float64 set by
// this same package earlier in the same in-memory doc (e.g. a handler that
// mutates then immediately reads back without a Serialize/Parse round trip).
func numberOf(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	default:
		return 0, false
	}
}

// NetClass is the typed, API-facing read view of one net_settings.classes[]
// entry (GET responses only -- all mutation goes through the map-level
// helpers above to preserve untouched fields' exact source text).
type NetClass struct {
	Name             string  `json:"name"`
	Clearance        float64 `json:"clearance"`
	TrackWidth       float64 `json:"track_width"`
	ViaDiameter      float64 `json:"via_diameter"`
	ViaDrill         float64 `json:"via_drill"`
	MicroviaDiameter float64 `json:"microvia_diameter"`
	MicroviaDrill    float64 `json:"microvia_drill"`
	DiffPairWidth    float64 `json:"diff_pair_width"`
	DiffPairGap      float64 `json:"diff_pair_gap"`
	DiffPairViaGap   float64 `json:"diff_pair_via_gap"`
	BusWidth         float64 `json:"bus_width"`
	WireWidth        float64 `json:"wire_width"`
}

// ToNetClass reads m (as returned by NetClasses/FindNetClass) into the
// typed API view. Missing/non-numeric fields decode as zero rather than
// erroring -- a hand-authored or older-schema .kicad_pro may simply lack a
// newer field (e.g. bus_width predates KiCad adding buses).
func ToNetClass(m map[string]any) NetClass {
	get := func(key string) float64 {
		f, _ := numberOf(m[key])
		return f
	}
	name, _ := m["name"].(string)
	return NetClass{
		Name:             name,
		Clearance:        get("clearance"),
		TrackWidth:       get("track_width"),
		ViaDiameter:      get("via_diameter"),
		ViaDrill:         get("via_drill"),
		MicroviaDiameter: get("microvia_diameter"),
		MicroviaDrill:    get("microvia_drill"),
		DiffPairWidth:    get("diff_pair_width"),
		DiffPairGap:      get("diff_pair_gap"),
		DiffPairViaGap:   get("diff_pair_via_gap"),
		BusWidth:         get("bus_width"),
		WireWidth:        get("wire_width"),
	}
}

// NetClassPattern is the typed read view of a net_settings.netclass_patterns[] entry.
type NetClassPattern struct {
	NetClass string `json:"netclass"`
	Pattern  string `json:"pattern"`
}

// ToNetClassPattern reads m into the typed API view.
func ToNetClassPattern(m map[string]any) NetClassPattern {
	nc, _ := m["netclass"].(string)
	p, _ := m["pattern"].(string)
	return NetClassPattern{NetClass: nc, Pattern: p}
}
