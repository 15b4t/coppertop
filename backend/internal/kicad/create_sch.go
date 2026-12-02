package kicad

import (
	"strconv"
	"strings"
)

// This file's constructors are schematic-side counterparts of create.go's
// board-side ones (NewSegment, NewVia, ...): "this platform's own
// consistent, single-line format for newly-created nodes" (NewSegment's own
// doc comment), not a claim of byte-for-byte matching KiCad's own
// multi-line pretty-printing for hand-authored content. Every shape below
// is verified against real corpus files
// (backend/testdata/schematics/complex_hierarchy.kicad_sch), cited per
// constructor.

// NewWire constructs a new (wire ...) node, matching the real, verified
// shape (complex_hierarchy.kicad_sch line 493): "(wire (pts (xy X1 Y1) (xy
// X2 Y2)) (stroke (width 0) (type solid)) (uuid|tstamp ID))". Real files
// use stroke width 0 (meaning "default width," the same convention used
// elsewhere in this format) for every wire in this project's corpus.
func (d *Document) NewWire(x1, y1, x2, y2 float64, identity string, style IdentityStyle) Node {
	pts := d.List(" ", d.Atom("", "pts"),
		d.List(" ", d.Atom("", "xy"), d.Atom(" ", formatNumber(x1)), d.Atom(" ", formatNumber(y1))),
		d.List(" ", d.Atom("", "xy"), d.Atom(" ", formatNumber(x2)), d.Atom(" ", formatNumber(y2))),
	)
	stroke := d.List(" ",
		d.Atom("", "stroke"),
		d.singleValue("width", formatNumber(0)),
		d.List(" ", d.Atom("", "type"), d.Atom(" ", "solid")),
	)
	return d.List("", d.Atom("", "wire"), pts, stroke, d.identityChild(style, identity))
}

// NewJunction constructs a new (junction ...) node, matching the real,
// verified shape (complex_hierarchy.kicad_sch line 468): "(junction (at X
// Y) (diameter 1.016) (color 0 0 0 0) (uuid|tstamp ID))". diameter 1.016 and
// color "0 0 0 0" (meaning "use the theme default," the corpus's own only
// observed value for both fields) are constants, not per-instance
// parameters -- every real junction in this project's corpus uses them.
func (d *Document) NewJunction(x, y float64, identity string, style IdentityStyle) Node {
	color := d.List(" ",
		d.Atom("", "color"),
		d.Atom(" ", "0"), d.Atom(" ", "0"), d.Atom(" ", "0"), d.Atom(" ", "0"),
	)
	return d.List("",
		d.Atom("", "junction"),
		d.xyPair("at", x, y),
		d.singleValue("diameter", formatNumber(1.016)),
		color,
		d.identityChild(style, identity),
	)
}

// NewNoConnect constructs a new (no_connect ...) node, matching the real,
// verified shape (complex_hierarchy.kicad_sch line 490): "(no_connect (at X
// Y) (uuid|tstamp ID))".
func (d *Document) NewNoConnect(x, y float64, identity string, style IdentityStyle) Node {
	return d.List("", d.Atom("", "no_connect"), d.xyPair("at", x, y), d.identityChild(style, identity))
}

// schFontSize is this platform's own fixed default text size (mm) for
// newly-created label/property text -- matches the corpus's own single
// most common real value (frontend/src/engine/schematic/bake.ts's
// DEFAULT_FONT_SIZE), not a per-node parameter this first cut exposes.
const schFontSize = 1.27

func (d *Document) fontEffects(hide bool) Node {
	font := d.List(" ", d.Atom("", "font"),
		d.List(" ", d.Atom("", "size"), d.Atom(" ", formatNumber(schFontSize)), d.Atom(" ", formatNumber(schFontSize))),
	)
	if hide {
		return d.List(" ", d.Atom("", "effects"), font, d.Atom(" ", "hide"))
	}
	return d.List(" ", d.Atom("", "effects"), font)
}

// NewLabel constructs a new (label ...) local net label, matching the
// real, verified shape (complex_hierarchy.kicad_sch line 670): `(label
// "TEXT" (at X Y ANGLE) (effects (font (size 1.524 1.524)) (justify left
// bottom)) (uuid|tstamp ID))`. This constructor omits the real file's own
// `(fields_autoplaced)` marker and `(justify ...)` hint -- both are cosmetic
// KiCad auto-placement metadata (confirmed optional: this project's own
// schview extraction never reads either), not structural to what a label
// means, so newly-created labels default to plain, unjustified text.
func (d *Document) NewLabel(text string, x, y, angle float64, identity string, style IdentityStyle) Node {
	return d.List("",
		d.Atom("", "label"),
		d.Atom(" ", QuoteString(text)),
		d.schAtNode(x, y, angle),
		d.fontEffects(false),
		d.identityChild(style, identity),
	)
}

// SymbolPin is one placed-instance pin reference this platform writes as
// `(pin "NUMBER" (uuid|tstamp ID))` -- verified against
// complex_hierarchy.kicad_sch (e.g. line 690: `(pin "1" (uuid ...))`).
// Number is the library definition's own pin number (schview.Pin.Number);
// Identity is a freshly generated identity for this specific placed pin
// (distinct from both the symbol instance's own identity and the library
// definition's pin, since a real file gives every placed pin its own uuid
// -- confirmed: no real placed pin reuses its symbol instance's uuid).
type SymbolPin struct {
	Number   string
	Identity string
}

// NewSymbolInstanceParams is everything NewSymbolInstance needs beyond
// identity/style -- the placement-time facts a caller (schsession.CreateSymbol)
// already has after resolving a symbollib.Symbol and picking a unit/reference.
type NewSymbolInstanceParams struct {
	LibID       string // "Library:Name", e.g. "Device:R" -- the placed instance's lib_id, matching its lib_symbols cache key
	X, Y, Angle float64
	Mirror      string // "x", "y", or "" -- same convention as schview.Symbol.Mirror
	Unit        int
	Reference   string
	Value       string
	Footprint   string // "" if none chosen yet
	Datasheet   string // "" if none
	Pins        []SymbolPin
	ProjectName string // this platform's own `(instances (project "..." ...))` label -- see doc comment below
	// RootSheetUUID is the target schematic document's own root
	// `(uuid ...)` value -- real KiCad paths every placed instance's
	// `(instances (project ... (path "/<RootSheetUUID>" ...)))` by it, even
	// in a single-sheet document with no real hierarchy (see
	// NewSymbolInstance's own doc comment for the real evidence this was
	// verified against).
	RootSheetUUID string
}

// NewSymbolInstance constructs a new placed `(symbol ...)` instance,
// matching the real, verified shape
// (complex_hierarchy.kicad_sch lines 675-699, the placed CONN_2 instance):
// "(symbol (lib_id "Lib:Name") (at X Y ANGLE) [(mirror M)] (unit U) (in_bom
// yes) (on_board yes) (dnp no) (uuid|tstamp ID) (property "Reference" "REF"
// (at ..) (effects ..)) (property "Value" "VAL" (at ..) (effects ..))
// (property "Footprint" "FP" (at ..) (effects (font ..) hide)) (property
// "Datasheet" "DS" (at ..) (effects (font ..) hide)) (pin "N" (uuid ID))...
// (instances (project "NAME" (path "/" (reference "REF") (unit U)))))".
//
// Property `(at ...)` positions are a deliberate, disclosed simplification:
// real KiCad rotates/mirrors each property's own library-template offset
// together with the symbol instance's own transform, which is real,
// verified geometry this project's render path already implements for
// *body* graphics (transform.ts's symbolTransform) but not yet for
// per-property text placement, and property position is purely cosmetic
// (it does not affect connectivity, netlist, ERC, or DRC -- confirmed by
// this project's own schview extraction, which reads Reference/Value only
// as plain strings, never their position). This constructor places
// Reference/Value at small fixed offsets from the instance's own absolute
// (X, Y) instead, and Footprint/Datasheet hidden at the instance origin --
// the same "this platform's own consistent format for newly-created
// nodes" latitude NewSegment's doc comment already establishes, applied
// here to a cosmetic field specifically so it isn't confused with a
// guessed structural fact.
//
// ProjectName fills the `(instances (project "NAME" ...))` block's project
// label. Real KiCad uses the actual KiCad project's own name here, which
// this platform's document model has no equivalent concept of yet (single-
// sheet-only, the original planning notes decision #3 -- there is no multi-file
// project structure to name); the caller passes this platform's own
// project ID so the field is at least stable and non-empty, not a
// guessed/invented external fact.
//
// path is "/" + RootSheetUUID -- single-sheet-only, so this is always the
// root (and only) sheet's own path, but NOT a bare "/" (a real, corrected
// file-format fact: an earlier draft used a bare "/", which real
// kicad-cli's own schematic loader rejects outright, "Failed to load
// schematic", exit 3 -- caught by real Docker-backed kicad-cli
// verification during Phase 3 slice 5, not by this project's own lenient
// parser or its byte-exact round-trip tests, neither of which check
// cross-field consistency against a real KiCad loader. Verified against a
// real placed instance, backend/testdata/schematics/Arduino_Uno.kicad_sch
// line 779: `(path "/e63e39d7-6ac0-4ffd-8aa3-1841a4541b55" ...)`, where
// e63e39d7-... is that exact file's own root `(uuid ...)` value -- i.e.
// even a single-sheet schematic's own placed instances path by the root
// sheet's real UUID, never a bare "/", contrary to this constructor's own
// original doc comment).
func (d *Document) NewSymbolInstance(p NewSymbolInstanceParams, identity string, style IdentityStyle) Node {
	sym := d.List("",
		d.Atom("", "symbol"),
		d.singleValue("lib_id", QuoteString(p.LibID)),
	)
	sym.AppendChild(d.schAtNode(p.X, p.Y, p.Angle))
	if p.Mirror == "x" || p.Mirror == "y" {
		sym.AppendChild(d.List(" ", d.Atom("", "mirror"), d.Atom(" ", p.Mirror)))
	}
	sym.AppendChild(d.singleValue("unit", strconv.Itoa(p.Unit)))
	sym.AppendChild(d.List(" ", d.Atom("", "in_bom"), d.Atom(" ", "yes")))
	sym.AppendChild(d.List(" ", d.Atom("", "on_board"), d.Atom(" ", "yes")))
	sym.AppendChild(d.List(" ", d.Atom("", "dnp"), d.Atom(" ", "no")))
	sym.AppendChild(d.identityChild(style, identity))

	sym.AppendChild(d.symbolProperty("Reference", p.Reference, p.X+2, p.Y-2, false))
	sym.AppendChild(d.symbolProperty("Value", p.Value, p.X+2, p.Y+2, false))
	sym.AppendChild(d.symbolProperty("Footprint", p.Footprint, p.X, p.Y, true))
	sym.AppendChild(d.symbolProperty("Datasheet", p.Datasheet, p.X, p.Y, true))

	for _, pin := range p.Pins {
		sym.AppendChild(d.List(" ",
			d.Atom("", "pin"),
			d.Atom(" ", QuoteString(pin.Number)),
			d.identityChild(style, pin.Identity),
		))
	}

	path := d.List(" ",
		d.Atom("", "path"),
		d.Atom(" ", QuoteString("/"+p.RootSheetUUID)),
		d.List(" ", d.Atom("", "reference"), d.Atom(" ", QuoteString(p.Reference))),
		d.List(" ", d.Atom("", "unit"), d.Atom(" ", strconv.Itoa(p.Unit))),
	)
	project := d.List(" ", d.Atom("", "project"), d.Atom(" ", QuoteString(p.ProjectName)), path)
	sym.AppendChild(d.List(" ", d.Atom("", "instances"), project))

	return sym
}

// schAtNode builds a schematic-side `(at X Y ANGLE)` node that always
// carries all three arguments, even when angle is 0 -- a real, verified
// difference from the PCB side's NewAtNode (which omits a zero angle,
// matching real placed *footprints'* own convention): every real placed
// *schematic symbol's* own `(at ...)` node, and every real
// `(property ...)` node's own `(at ...)`, always carries the angle
// argument, confirmed against every single one in
// backend/testdata/schematics/Arduino_Uno.kicad_sch (both the symbol's own
// placement, e.g. line 754's `(at 39.37 39.37 0)`, and every property, e.g.
// line 13's `(at 0 7.62 0)` -- grep-checked, not sampled). A real bug this
// fixed: reusing NewAtNode (2-argument `(at X Y)` for a zero angle) for
// either of these produced a file real kicad-cli's own schematic loader
// rejects outright ("Failed to load schematic", exit 3) -- caught by real
// Docker-backed kicad-cli verification (Phase 3 slice 5) after an initial,
// wrong guess (this project's own byte-exact round-trip tests don't check
// this kind of real-loader structural requirement, and neither does this
// project's own lenient parser).
func (d *Document) schAtNode(x, y, angle float64) Node {
	return d.List(" ",
		d.Atom("", "at"),
		d.Atom(" ", formatNumber(x)),
		d.Atom(" ", formatNumber(y)),
		d.Atom(" ", formatNumber(angle)),
	)
}

func (d *Document) symbolProperty(name, value string, x, y float64, hide bool) Node {
	return d.List(" ",
		d.Atom("", "property"),
		d.Atom(" ", QuoteString(name)),
		d.Atom(" ", QuoteString(value)),
		d.schAtNode(x, y, 0),
		d.fontEffects(hide),
	)
}

// NewGenericSymbolDefinition constructs a synthetic lib_symbols entry for
// a PCB footprint that couldn't be confidently resolved to a real
// schematic symbol (internal/schgen's conservative footprint-library-name
// pattern match, with an honest fallback rather than a wrong guess).
// Pins are numbered/named to match the footprint's own real pad
// numbers/names one-for-one, so net-label connectivity is still exactly
// correct even though the symbol's shape is generic -- stacked evenly down
// the left side of a plain rectangle, a "?" mark on the body making it
// visually unmistakable from a real resolved part. symbolName should make
// this equally unambiguous in the lib_id itself (schgen's own naming
// convention prefixes it, e.g. "Generated:UNRESOLVED_3").
//
// Shape mirrors the real, two-level convention verified against
// internal/symbollib/seed/Device.kicad_sym's own "R" entry (graphics in a
// "<Name>_0_1" sub-block, pins in a "<Name>_1_1" sub-block) and against
// Connector_Generic:Conn_01x06 (backend/testdata/schematics/
// Arduino_Uno.kicad_sch) for the top-level embedded key being the full
// "Library:Name" string. Pin `(at x y angle)` direction convention
// (angle 0 = pin extends in +X from its connection point toward the body)
// is verified against Device:R's own real pins (angle 270/90 pins whose
// connection point is exactly `length` away from the rectangle edge in the
// -Y/+Y direction respectively).
//
// Also returns each pin's real local (unrotated) position -- a caller
// placing the resulting instance unrotated (schgen.Generate's own
// disclosed simplification) needs this to compute a real world pin
// position for net-label placement, the same way it would read
// schview.SymbolDef.Pins' X/Y for a real resolved symbol; this return
// value exists so a synthetic definition offers the identical shape of
// fact, not a second, inconsistent way to get at pin geometry.
func (d *Document) NewGenericSymbolDefinition(symbolName string, pinNumbers []string) (Node, []GeneratedPin) {
	const pinSpacing = 2.54
	const pinLength = 2.54
	const rectWidth = 10.16

	// Sub-block names use only the bare name part, never the "Library:"
	// prefix -- a real, verified file-format requirement, not a style
	// choice: a sub-block named with the colon included (e.g.
	// "Generated:UNRESOLVED_1_1_1") makes real kicad-cli refuse to load
	// the file at all ("Failed to load schematic", exit 3, no further
	// detail given), confirmed by bisecting a real load failure down to
	// exactly this one node down to a real KiCad 10.0.6 install
	// (tmp/kicad10, matching this template's own generator_version) --
	// every real corpus sub-block name (Device.kicad_sym's "R_0_1"/
	// "R_1_1", Arduino_Uno.kicad_sch's embedded "Conn_01x06_1_1") already
	// uses the bare name, this just wasn't checked before generating one
	// with a colon in it.
	bareName := symbolName
	if i := strings.LastIndex(symbolName, ":"); i >= 0 {
		bareName = symbolName[i+1:]
	}

	n := len(pinNumbers)
	halfHeight := float64(n-1) * pinSpacing / 2
	if halfHeight < pinSpacing {
		halfHeight = pinSpacing
	}
	top := halfHeight + pinSpacing/2

	def := d.List("", d.Atom("", "symbol"), d.Atom(" ", QuoteString(symbolName)))
	def.AppendChild(d.List(" ", d.Atom("", "pin_names"), d.List(" ", d.Atom("", "offset"), d.Atom(" ", formatNumber(0)))))
	def.AppendChild(d.List(" ", d.Atom("", "in_bom"), d.Atom(" ", "yes")))
	def.AppendChild(d.List(" ", d.Atom("", "on_board"), d.Atom(" ", "yes")))
	def.AppendChild(d.symbolProperty("Reference", "U", 0, top+schFontSize, false))
	def.AppendChild(d.symbolProperty("Value", symbolName, 0, -(top + schFontSize), false))

	graphics := d.List(" ", d.Atom("", "symbol"), d.Atom(" ", QuoteString(bareName+"_0_1")))
	graphics.AppendChild(d.List(" ",
		d.Atom("", "rectangle"),
		d.List(" ", d.Atom("", "start"), d.Atom(" ", formatNumber(0)), d.Atom(" ", formatNumber(top))),
		d.List(" ", d.Atom("", "end"), d.Atom(" ", formatNumber(rectWidth)), d.Atom(" ", formatNumber(-top))),
		d.List(" ", d.Atom("", "stroke"),
			d.List(" ", d.Atom("", "width"), d.Atom(" ", formatNumber(0.254))),
			d.List(" ", d.Atom("", "type"), d.Atom(" ", "default")),
		),
		d.List(" ", d.Atom("", "fill"), d.List(" ", d.Atom("", "type"), d.Atom(" ", "none"))),
	))
	graphics.AppendChild(d.List(" ",
		d.Atom("", "text"),
		d.Atom(" ", QuoteString("?")),
		d.schAtNode(rectWidth/2, 0, 0),
		d.fontEffects(false),
	))
	def.AppendChild(graphics)

	pins := d.List(" ", d.Atom("", "symbol"), d.Atom(" ", QuoteString(bareName+"_1_1")))
	positions := make([]GeneratedPin, 0, n)
	for i, number := range pinNumbers {
		y := top - pinSpacing/2 - float64(i)*pinSpacing
		pins.AppendChild(d.List(" ",
			d.Atom("", "pin"), d.Atom(" ", "passive"), d.Atom(" ", "line"),
			d.schAtNode(-pinLength, y, 0),
			d.List(" ", d.Atom("", "length"), d.Atom(" ", formatNumber(pinLength))),
			d.List(" ", d.Atom("", "name"), d.Atom(" ", QuoteString("~")), d.fontEffects(false)),
			d.List(" ", d.Atom("", "number"), d.Atom(" ", QuoteString(number)), d.fontEffects(false)),
		))
		positions = append(positions, GeneratedPin{Number: number, X: -pinLength, Y: y})
	}
	def.AppendChild(pins)

	return def, positions
}

// GeneratedPin is one pin's number and real local (unrotated) position, as
// returned by NewGenericSymbolDefinition.
type GeneratedPin struct {
	Number string
	X, Y   float64
}
