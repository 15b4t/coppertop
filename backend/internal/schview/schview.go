// Package schview is the Phase 2 `.kicad_sch` format spike
// (docs/history/plan/phase_02.md §2.4's schematic-format-spike bullet). It walks
// a parsed schematic tree and extracts symbols, wires, junctions, and
// hierarchical sheets, using internal/kicad's existing lossless
// S-expression lexer/parser/serializer completely unmodified (see
// docs/architecture/kicad-format-and-parsing.md's "What it does").
//
// This is intentionally small and read-oriented -- a spike deliverable, not
// a production schematic engine. It does not mutate anything, has no
// protocol surface, and does not touch internal/kicad, internal/ws, or
// internal/session. See docs/history/spikes/phase02_kicad_sch_spike.md for the
// written findings this package's tests exist to back up with real
// evidence.
package schview

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// ParseSource parses raw .kicad_sch source into a lossless *kicad.Document,
// reusing internal/kicad's lexer/parser/serializer exactly as they are.
//
// A .kicad_sch file is the same S-expression grammar as a .kicad_pcb file --
// same parenthesized lists, same bare/quoted atom rules, same escaping --
// confirming the grammar-level half of the schematic-editor's own
// hypothesis (docs/architecture/schematic-editor.md's "What it is"). The
// root list's head is the only difference the grammar sees,
// so kicad.ParseAsSchematic handles it directly with no shimming of the
// source bytes; this package's earlier 10-byte "(kicad_sch" -> "(kicad_pcb"
// prefix swap existed only because the parser's root-head check used to be
// hardcoded to the board format, and is gone now that it's parameterized.
func ParseSource(ctx context.Context, src string) (*kicad.Document, error) {
	doc, err := kicad.ParseAsSchematic(ctx, src)
	if err != nil {
		return nil, fmt.Errorf("schview: %w", err)
	}
	return doc, nil
}

// InstancePath is one entry of an `(instances (project "name" (path
// "/uuid/uuid" ...)))` block. Both symbols and sheets carry this shape
// (see docs/architecture/schematic-editor.md's "Schematic → PCB sync:
// forward-instantiation only" for the UUID-path matching question this
// relates to); symbol paths carry a
// (reference)/(unit) pair, sheet paths carry a (page) instead. Both are
// represented here uniformly, with the unused field left zero.
type InstancePath struct {
	Project   string `json:"project,omitempty"`
	Path      string `json:"path"`                // "/" or "/<sheet-uuid>[/<sheet-uuid>...]"
	Page      string `json:"page,omitempty"`      // sheet instances only
	Reference string `json:"reference,omitempty"` // symbol instances only
	Unit      int    `json:"unit,omitempty"`      // symbol instances only
}

// Symbol is one placed `(symbol (lib_id ...) ...)` instance.
type Symbol struct {
	UUID      string         `json:"uuid"`
	LibID     string         `json:"lib_id"`
	X         float64        `json:"x"`
	Y         float64        `json:"y"`
	Angle     float64        `json:"angle"`
	Mirror    string         `json:"mirror,omitempty"` // "x", "y", or "" if absent
	Unit      int            `json:"unit"`
	Reference string         `json:"reference"`
	Value     string         `json:"value"`
	Footprint string         `json:"footprint,omitempty"`
	Instances []InstancePath `json:"instances,omitempty"`
}

// Wire is a two-point `(wire (pts (xy ..) (xy ..)) ...)` segment. Real
// files can carry more than two points per wire in principle; this spike's
// corpus only exercises two-point wires (verified below, not assumed), so
// only the first and last point are kept -- WireAllPoints exists for a
// caller that needs every point.
type Wire struct {
	UUID       string  `json:"uuid"`
	X1         float64 `json:"x1"`
	Y1         float64 `json:"y1"`
	X2         float64 `json:"x2"`
	Y2         float64 `json:"y2"`
	PointCount int     `json:"point_count"` // total (xy ..) points actually present, for callers that need to know if >2 was seen
}

// Junction is a `(junction (at x y) ...)` node.
type Junction struct {
	UUID string  `json:"uuid"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Sheet is a `(sheet (at x y) (size w h) ...)` hierarchical sheet
// placeholder -- the node a parent schematic uses to embed a child
// .kicad_sch file.
type Sheet struct {
	UUID      string         `json:"uuid"`
	Name      string         `json:"name"` // (property "Sheetname" ...)
	File      string         `json:"file"` // (property "Sheetfile" ...)
	X         float64        `json:"x"`
	Y         float64        `json:"y"`
	W         float64        `json:"w"`
	H         float64        `json:"h"`
	Instances []InstancePath `json:"instances,omitempty"`
}

// Label is a `(label "text" (at x y angle) ...)` local net label. Real shape
// confirmed against Arduino_Uno.kicad_sch (e.g. line 649): `(label "RX{slash}0"
// (at 74.93 77.47 180) (fields_autoplaced) (effects ...) (uuid ...))`.
// `hierarchical_label`/`global_label` are a different node head entirely and
// do not appear anywhere in this package's corpus (grep-verified) -- not
// extracted here; see docs/history/spikes/phase02_kicad_sch_spike.md's disclosed gap.
type Label struct {
	UUID  string  `json:"uuid"`
	Text  string  `json:"text"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Angle float64 `json:"angle"`
}

// NoConnect is a `(no_connect (at x y) (uuid ...))` node, confirmed against
// complex_hierarchy.kicad_sch (e.g. line 490).
type NoConnect struct {
	UUID string  `json:"uuid"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Text is a free `(text "text" (at x y angle) (effects ...) (uuid ...))`
// node, confirmed against ampli_ht.kicad_sch (e.g. line 974) -- real text
// can contain literal "\n" sequences and (effects ...) can carry `bold`/
// `italic` keywords, neither of which this struct interprets; callers get
// the raw string and let the renderer decide.
type Text struct {
	UUID  string  `json:"uuid"`
	Value string  `json:"value"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Angle float64 `json:"angle"`
}

// Point is one `(xy x y)` entry of a `(pts ...)` list.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Rectangle is a `(rectangle (start x1 y1) (end x2 y2) (stroke ...) (fill
// ...))` symbol-body graphic, confirmed against real lib_symbols entries
// (e.g. Arduino_Uno.kicad_sch's Conn_01x06_1_1 sub-symbol). StrokeType and
// FillType are stored as the raw keyword actually present in the file
// (e.g. "default", "none", "background") -- this package does not assume a
// closed set for either, since the corpus already shows more than one real
// fill value ("none" and "background" both occur).
type Rectangle struct {
	Unit        int     `json:"unit"`
	X1          float64 `json:"x1"`
	Y1          float64 `json:"y1"`
	X2          float64 `json:"x2"`
	Y2          float64 `json:"y2"`
	StrokeWidth float64 `json:"stroke_width"`
	StrokeType  string  `json:"stroke_type"`
	FillType    string  `json:"fill_type"`
}

// Circle is a `(circle (center x y) (radius r) (stroke ...) (fill ...))`
// symbol-body graphic, confirmed against real lib_symbols entries (e.g.
// complex_hierarchy.kicad_sch's VCC_0_1 sub-symbol).
type Circle struct {
	Unit        int     `json:"unit"`
	CX          float64 `json:"cx"`
	CY          float64 `json:"cy"`
	R           float64 `json:"r"`
	StrokeWidth float64 `json:"stroke_width"`
	StrokeType  string  `json:"stroke_type"`
	FillType    string  `json:"fill_type"`
}

// Polyline is a `(polyline (pts (xy ..) (xy ..) ...) (stroke ...) (fill
// ...))` symbol-body graphic, confirmed against real lib_symbols entries
// (e.g. Arduino_Uno.kicad_sch's power-symbol sub-symbols). Unlike Wire
// (which only keeps two endpoints, matching this spike's wire corpus),
// every point is kept here -- a symbol body's real shape (e.g. a
// power-flag arrow) depends on interior vertices, not just the first/last.
type Polyline struct {
	Unit        int     `json:"unit"`
	Points      []Point `json:"points"`
	StrokeWidth float64 `json:"stroke_width"`
	StrokeType  string  `json:"stroke_type"`
	FillType    string  `json:"fill_type"`
}

// Pin is a `(pin <electrical-type> <graphic-style> (at x y angle) (length
// l) (name "n" ...) (number "n" ...))` symbol-body pin, confirmed against
// real lib_symbols entries. ElectricalType values actually observed in this
// package's corpus: "input", "output", "passive", "power_in", "power_out".
// GraphicStyle values actually observed: "line", "inverted" (inverted only
// seen on a "passive"-typed pin). Neither field is validated against a
// closed set -- an unrecognized real-world value is stored as-is rather
// than rejected, since this package's job is lossless extraction, not
// schema enforcement.
type Pin struct {
	Unit           int     `json:"unit"`
	ElectricalType string  `json:"electrical_type"`
	GraphicStyle   string  `json:"graphic_style"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Angle          float64 `json:"angle"`
	Length         float64 `json:"length"`
	Name           string  `json:"name"`
	Number         string  `json:"number"`
}

// SymbolDef is one distinct library symbol definition from a file's own
// embedded `(lib_symbols ...)` cache (see docs/architecture/schematic-editor.md's
// "Symbol library resolution" -- the spike found this cache is
// authoritative for rendering an already-saved
// file, no sym-lib-table lookup needed). A real definition nests one or
// more `(symbol "<partname>_<unit>_<style>" ...)` sub-blocks holding the
// actual graphics/pins (confirmed against real files: e.g.
// "complex_hierarchy_schlib:LM358N" nests "LM358N_0_1"/"LM358N_1_1"/
// "LM358N_2_1" for a 2-unit dual op-amp, where unit 0 holds graphics shared
// across every unit). Rendering a placed Symbol instance with a given Unit
// means drawing this definition's unit-0 primitives unioned with that
// specific unit's own primitives.
type SymbolDef struct {
	LibID      string      `json:"lib_id"`
	Rectangles []Rectangle `json:"rectangles,omitempty"`
	Circles    []Circle    `json:"circles,omitempty"`
	Polylines  []Polyline  `json:"polylines,omitempty"`
	Pins       []Pin       `json:"pins,omitempty"`
}

// Schematic is this spike's extracted view of one parsed .kicad_sch file.
type Schematic struct {
	Version   string `json:"version"`
	Generator string `json:"generator"`
	UUID      string `json:"uuid"` // this file's own root (uuid ...) -- the sheet's own identity

	LibSymbolIDs []string              `json:"lib_symbol_ids,omitempty"` // keys of this file's embedded (lib_symbols ...) cache
	SymbolDefs   map[string]*SymbolDef `json:"symbol_defs,omitempty"`    // real body/pin graphics, keyed by lib_id -- see SymbolDef
	Symbols      []Symbol              `json:"symbols,omitempty"`
	Wires        []Wire                `json:"wires,omitempty"`
	Junctions    []Junction            `json:"junctions,omitempty"`
	Sheets       []Sheet               `json:"sheets,omitempty"`
	Labels       []Label               `json:"labels,omitempty"`
	NoConnects   []NoConnect           `json:"no_connects,omitempty"`
	Texts        []Text                `json:"texts,omitempty"`

	// RootSheetInstances is the top-level (sheet_instances ...) block --
	// a direct list of (path (page ..)) entries, no (project ..) wrapper.
	// This is a different shape from the per-symbol/per-sheet (instances
	// (project ..)) blocks below it; see the spike report for why.
	RootSheetInstances []InstancePath `json:"root_sheet_instances,omitempty"`

	// UnresolvedLibIDs lists every placed Symbol.LibID that does NOT
	// appear as a key in this same file's own LibSymbolIDs. Empty on every
	// real file this spike checked -- see the spike report's answer, now
	// also documented in docs/architecture/schematic-editor.md's "Symbol
	// library resolution" (embedded-cache resolution, not a separate
	// sym-lib-table lookup, at least for rendering an already-saved file).
	UnresolvedLibIDs []string `json:"unresolved_lib_ids,omitempty"`
}

// Extract walks a parsed .kicad_sch document (see ParseSource) and builds a
// Schematic. It does not resolve cross-file references (a sheet's own
// child file is a separate document); callers walk the hierarchy by
// parsing each Sheet.File separately.
func Extract(doc *kicad.Document) (*Schematic, error) {
	root := doc.Root()
	if root.Head() != "kicad_sch" {
		return nil, fmt.Errorf("schview: not a kicad_sch document (head=%q)", root.Head())
	}

	sch := &Schematic{}
	if v := root.Child("version"); !v.IsNil() && v.NumChildren() > 1 {
		sch.Version = unquote(v.ChildAt(1).Raw())
	}
	if g := root.Child("generator"); !g.IsNil() && g.NumChildren() > 1 {
		sch.Generator = unquote(g.ChildAt(1).Raw())
	}
	if u := root.Child("uuid"); !u.IsNil() && u.NumChildren() > 1 {
		sch.UUID = unquote(u.ChildAt(1).Raw())
	}

	libSet := make(map[string]bool)
	sch.SymbolDefs = make(map[string]*SymbolDef)
	for c := range root.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "lib_symbols":
			for def := range c.Children() {
				if def.Kind() == kicad.KindList && def.Head() == "symbol" && def.NumChildren() > 1 {
					id := unquote(def.ChildAt(1).Raw())
					sch.LibSymbolIDs = append(sch.LibSymbolIDs, id)
					libSet[id] = true
					sch.SymbolDefs[id] = ParseSymbolDef(id, def)
				}
			}
		case "symbol":
			sch.Symbols = append(sch.Symbols, parseSymbol(c))
		case "wire":
			sch.Wires = append(sch.Wires, parseWire(c))
		case "junction":
			sch.Junctions = append(sch.Junctions, parseJunction(c))
		case "sheet":
			sch.Sheets = append(sch.Sheets, parseSheet(c))
		case "sheet_instances":
			sch.RootSheetInstances = parseRootSheetInstances(c)
		case "label":
			sch.Labels = append(sch.Labels, parseLabel(c))
		case "no_connect":
			sch.NoConnects = append(sch.NoConnects, parseNoConnect(c))
		case "text":
			sch.Texts = append(sch.Texts, parseText(c))
		}
	}

	for _, s := range sch.Symbols {
		if s.LibID != "" && !libSet[s.LibID] {
			sch.UnresolvedLibIDs = append(sch.UnresolvedLibIDs, s.LibID)
		}
	}

	return sch, nil
}

func parseSymbol(n kicad.Node) Symbol {
	s := Symbol{}
	if lib := n.Child("lib_id"); !lib.IsNil() && lib.NumChildren() > 1 {
		s.LibID = unquote(lib.ChildAt(1).Raw())
	}
	if at := n.Child("at"); !at.IsNil() {
		if at.NumChildren() > 1 {
			s.X = parseFloat(at.ChildAt(1).Raw())
		}
		if at.NumChildren() > 2 {
			s.Y = parseFloat(at.ChildAt(2).Raw())
		}
		if at.NumChildren() > 3 {
			s.Angle = parseFloat(at.ChildAt(3).Raw())
		}
	}
	if m := n.Child("mirror"); !m.IsNil() && m.NumChildren() > 1 {
		s.Mirror = m.ChildAt(1).Raw()
	}
	if u := n.Child("unit"); !u.IsNil() && u.NumChildren() > 1 {
		s.Unit, _ = strconv.Atoi(u.ChildAt(1).Raw())
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		s.UUID = unquote(uid.ChildAt(1).Raw())
	}
	for _, p := range allChildren(n, "property") {
		if p.NumChildren() < 3 {
			continue
		}
		name := unquote(p.ChildAt(1).Raw())
		val := unquote(p.ChildAt(2).Raw())
		switch name {
		case "Reference":
			s.Reference = val
		case "Value":
			s.Value = val
		case "Footprint":
			s.Footprint = val
		}
	}
	if inst := n.Child("instances"); !inst.IsNil() {
		s.Instances = parseInstances(inst)
	}
	return s
}

func parseWire(n kicad.Node) Wire {
	w := Wire{}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		w.UUID = unquote(uid.ChildAt(1).Raw())
	}
	if pts := n.Child("pts"); !pts.IsNil() {
		var xy []kicad.Node
		for c := range pts.Children() {
			if c.Kind() == kicad.KindList && c.Head() == "xy" {
				xy = append(xy, c)
			}
		}
		w.PointCount = len(xy)
		if len(xy) >= 1 && xy[0].NumChildren() > 2 {
			w.X1 = parseFloat(xy[0].ChildAt(1).Raw())
			w.Y1 = parseFloat(xy[0].ChildAt(2).Raw())
		}
		if len(xy) >= 2 {
			last := xy[len(xy)-1]
			if last.NumChildren() > 2 {
				w.X2 = parseFloat(last.ChildAt(1).Raw())
				w.Y2 = parseFloat(last.ChildAt(2).Raw())
			}
		}
	}
	return w
}

func parseJunction(n kicad.Node) Junction {
	j := Junction{}
	if at := n.Child("at"); !at.IsNil() && at.NumChildren() > 2 {
		j.X = parseFloat(at.ChildAt(1).Raw())
		j.Y = parseFloat(at.ChildAt(2).Raw())
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		j.UUID = unquote(uid.ChildAt(1).Raw())
	}
	return j
}

func parseSheet(n kicad.Node) Sheet {
	sh := Sheet{}
	if at := n.Child("at"); !at.IsNil() && at.NumChildren() > 2 {
		sh.X = parseFloat(at.ChildAt(1).Raw())
		sh.Y = parseFloat(at.ChildAt(2).Raw())
	}
	if sz := n.Child("size"); !sz.IsNil() && sz.NumChildren() > 2 {
		sh.W = parseFloat(sz.ChildAt(1).Raw())
		sh.H = parseFloat(sz.ChildAt(2).Raw())
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		sh.UUID = unquote(uid.ChildAt(1).Raw())
	}
	for _, p := range allChildren(n, "property") {
		if p.NumChildren() < 3 {
			continue
		}
		name := unquote(p.ChildAt(1).Raw())
		val := unquote(p.ChildAt(2).Raw())
		switch name {
		case "Sheetname":
			sh.Name = val
		case "Sheetfile":
			sh.File = val
		}
	}
	if inst := n.Child("instances"); !inst.IsNil() {
		sh.Instances = parseInstances(inst)
	}
	return sh
}

// parseInstances handles the `(instances (project "name" (path "/.."
// (page ..)|(reference ..)(unit ..))))` shape shared by symbols and sheets.
func parseInstances(n kicad.Node) []InstancePath {
	var out []InstancePath
	for _, proj := range allChildren(n, "project") {
		var projectName string
		if proj.NumChildren() > 1 {
			projectName = unquote(proj.ChildAt(1).Raw())
		}
		for _, p := range allChildren(proj, "path") {
			ip := InstancePath{Project: projectName}
			if p.NumChildren() > 1 {
				ip.Path = unquote(p.ChildAt(1).Raw())
			}
			if pg := p.Child("page"); !pg.IsNil() && pg.NumChildren() > 1 {
				ip.Page = unquote(pg.ChildAt(1).Raw())
			}
			if ref := p.Child("reference"); !ref.IsNil() && ref.NumChildren() > 1 {
				ip.Reference = unquote(ref.ChildAt(1).Raw())
			}
			if u := p.Child("unit"); !u.IsNil() && u.NumChildren() > 1 {
				ip.Unit, _ = strconv.Atoi(u.ChildAt(1).Raw())
			}
			out = append(out, ip)
		}
	}
	return out
}

// parseRootSheetInstances handles the top-level `(sheet_instances (path ".."
// (page ..)) ...)` shape -- direct paths, no (project ..) wrapper, unlike
// parseInstances above.
func parseRootSheetInstances(n kicad.Node) []InstancePath {
	var out []InstancePath
	for _, p := range allChildren(n, "path") {
		ip := InstancePath{}
		if p.NumChildren() > 1 {
			ip.Path = unquote(p.ChildAt(1).Raw())
		}
		if pg := p.Child("page"); !pg.IsNil() && pg.NumChildren() > 1 {
			ip.Page = unquote(pg.ChildAt(1).Raw())
		}
		out = append(out, ip)
	}
	return out
}

func parseLabel(n kicad.Node) Label {
	l := Label{}
	if n.NumChildren() > 1 {
		l.Text = unquote(n.ChildAt(1).Raw())
	}
	if at := n.Child("at"); !at.IsNil() {
		if at.NumChildren() > 1 {
			l.X = parseFloat(at.ChildAt(1).Raw())
		}
		if at.NumChildren() > 2 {
			l.Y = parseFloat(at.ChildAt(2).Raw())
		}
		if at.NumChildren() > 3 {
			l.Angle = parseFloat(at.ChildAt(3).Raw())
		}
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		l.UUID = unquote(uid.ChildAt(1).Raw())
	}
	return l
}

func parseNoConnect(n kicad.Node) NoConnect {
	nc := NoConnect{}
	if at := n.Child("at"); !at.IsNil() && at.NumChildren() > 2 {
		nc.X = parseFloat(at.ChildAt(1).Raw())
		nc.Y = parseFloat(at.ChildAt(2).Raw())
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		nc.UUID = unquote(uid.ChildAt(1).Raw())
	}
	return nc
}

func parseText(n kicad.Node) Text {
	t := Text{}
	if n.NumChildren() > 1 {
		t.Value = unquote(n.ChildAt(1).Raw())
	}
	if at := n.Child("at"); !at.IsNil() {
		if at.NumChildren() > 1 {
			t.X = parseFloat(at.ChildAt(1).Raw())
		}
		if at.NumChildren() > 2 {
			t.Y = parseFloat(at.ChildAt(2).Raw())
		}
		if at.NumChildren() > 3 {
			t.Angle = parseFloat(at.ChildAt(3).Raw())
		}
	}
	if uid := n.Child("uuid"); !uid.IsNil() && uid.NumChildren() > 1 {
		t.UUID = unquote(uid.ChildAt(1).Raw())
	}
	return t
}

// ParseSymbolDef walks one top-level `(symbol "<lib_id>" ...)` entry of a
// file's `(lib_symbols ...)` cache, collecting graphics/pins from every
// nested `(symbol "<partname>_<unit>_<style>" ...)` sub-block it contains
// (see SymbolDef's doc comment for why the nesting exists and what "unit"
// means). partname is derived from libID's own text after its last ':' --
// real files key sub-blocks by bare part name, not the full "library:part"
// lib_id (confirmed: "complex_hierarchy_schlib:LM358N" nests
// "LM358N_0_1"/"LM358N_1_1"/"LM358N_2_1").
//
// Exported (not just an Extract-internal helper) because internal/symbollib
// reuses it verbatim to parse a `.kicad_sym` library file's own top-level
// `(symbol "Name" ...)` nodes -- structurally the identical shape as one
// schematic's embedded `(lib_symbols (symbol ...))` cache entry (both
// verified directly against /usr/share/kicad/symbols/*.kicad_sym), just
// reached from a different root token.
func ParseSymbolDef(libID string, n kicad.Node) *SymbolDef {
	def := &SymbolDef{LibID: libID}
	partName := libID
	if i := strings.LastIndex(libID, ":"); i >= 0 {
		partName = libID[i+1:]
	}
	prefix := partName + "_"
	for sub := range n.Children() {
		if sub.Kind() != kicad.KindList || sub.Head() != "symbol" || sub.NumChildren() < 2 {
			continue
		}
		subName := unquote(sub.ChildAt(1).Raw())
		unit := 0
		if strings.HasPrefix(subName, prefix) {
			rest := strings.TrimPrefix(subName, prefix)
			if parts := strings.SplitN(rest, "_", 2); len(parts) == 2 {
				if u, err := strconv.Atoi(parts[0]); err == nil {
					unit = u
				}
			}
		}
		parseSymbolDefGraphics(sub, unit, def)
	}
	return def
}

func parseSymbolDefGraphics(n kicad.Node, unit int, def *SymbolDef) {
	for c := range n.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "rectangle":
			def.Rectangles = append(def.Rectangles, parseRectangle(c, unit))
		case "circle":
			def.Circles = append(def.Circles, parseCircle(c, unit))
		case "polyline":
			def.Polylines = append(def.Polylines, parsePolyline(c, unit))
		case "pin":
			def.Pins = append(def.Pins, parsePin(c, unit))
		}
	}
}

func parseStrokeFill(n kicad.Node) (width float64, strokeType, fillType string) {
	if s := n.Child("stroke"); !s.IsNil() {
		if w := s.Child("width"); !w.IsNil() && w.NumChildren() > 1 {
			width = parseFloat(w.ChildAt(1).Raw())
		}
		if t := s.Child("type"); !t.IsNil() && t.NumChildren() > 1 {
			strokeType = t.ChildAt(1).Raw()
		}
	}
	if f := n.Child("fill"); !f.IsNil() {
		if t := f.Child("type"); !t.IsNil() && t.NumChildren() > 1 {
			fillType = t.ChildAt(1).Raw()
		}
	}
	return width, strokeType, fillType
}

func parseRectangle(n kicad.Node, unit int) Rectangle {
	r := Rectangle{Unit: unit}
	if s := n.Child("start"); !s.IsNil() && s.NumChildren() > 2 {
		r.X1 = parseFloat(s.ChildAt(1).Raw())
		r.Y1 = parseFloat(s.ChildAt(2).Raw())
	}
	if e := n.Child("end"); !e.IsNil() && e.NumChildren() > 2 {
		r.X2 = parseFloat(e.ChildAt(1).Raw())
		r.Y2 = parseFloat(e.ChildAt(2).Raw())
	}
	r.StrokeWidth, r.StrokeType, r.FillType = parseStrokeFill(n)
	return r
}

func parseCircle(n kicad.Node, unit int) Circle {
	c := Circle{Unit: unit}
	if ctr := n.Child("center"); !ctr.IsNil() && ctr.NumChildren() > 2 {
		c.CX = parseFloat(ctr.ChildAt(1).Raw())
		c.CY = parseFloat(ctr.ChildAt(2).Raw())
	}
	if rad := n.Child("radius"); !rad.IsNil() && rad.NumChildren() > 1 {
		c.R = parseFloat(rad.ChildAt(1).Raw())
	}
	c.StrokeWidth, c.StrokeType, c.FillType = parseStrokeFill(n)
	return c
}

func parsePolyline(n kicad.Node, unit int) Polyline {
	p := Polyline{Unit: unit}
	if pts := n.Child("pts"); !pts.IsNil() {
		for c := range pts.Children() {
			if c.Kind() == kicad.KindList && c.Head() == "xy" && c.NumChildren() > 2 {
				p.Points = append(p.Points, Point{
					X: parseFloat(c.ChildAt(1).Raw()),
					Y: parseFloat(c.ChildAt(2).Raw()),
				})
			}
		}
	}
	p.StrokeWidth, p.StrokeType, p.FillType = parseStrokeFill(n)
	return p
}

func parsePin(n kicad.Node, unit int) Pin {
	p := Pin{Unit: unit}
	if n.NumChildren() > 1 {
		p.ElectricalType = n.ChildAt(1).Raw()
	}
	if n.NumChildren() > 2 {
		p.GraphicStyle = n.ChildAt(2).Raw()
	}
	if at := n.Child("at"); !at.IsNil() {
		if at.NumChildren() > 1 {
			p.X = parseFloat(at.ChildAt(1).Raw())
		}
		if at.NumChildren() > 2 {
			p.Y = parseFloat(at.ChildAt(2).Raw())
		}
		if at.NumChildren() > 3 {
			p.Angle = parseFloat(at.ChildAt(3).Raw())
		}
	}
	if l := n.Child("length"); !l.IsNil() && l.NumChildren() > 1 {
		p.Length = parseFloat(l.ChildAt(1).Raw())
	}
	if nm := n.Child("name"); !nm.IsNil() && nm.NumChildren() > 1 {
		p.Name = unquote(nm.ChildAt(1).Raw())
	}
	if num := n.Child("number"); !num.IsNil() && num.NumChildren() > 1 {
		p.Number = unquote(num.ChildAt(1).Raw())
	}
	return p
}

func allChildren(n kicad.Node, head string) []kicad.Node {
	var out []kicad.Node
	for c := range n.Children() {
		if c.Kind() == kicad.KindList && c.Head() == head {
			out = append(out, c)
		}
	}
	return out
}

// unquote strips a KiCad-style quoted-string atom's surrounding quotes and
// its two escape sequences (\" and \\). Atoms that are not quoted (bare
// numbers, bare identifiers like "eeschema" or a uuid) are returned as-is.
// This is deliberately minimal -- real KiCad string escaping may have more
// cases than this spike's real corpus exercised; see the spike report.
func unquote(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		inner := raw[1 : len(raw)-1]
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		return inner
	}
	return raw
}

func parseFloat(raw string) float64 {
	v, _ := strconv.ParseFloat(raw, 64)
	return v
}
