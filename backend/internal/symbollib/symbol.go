package symbollib

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schview"
)

// noCancelCtx is used for parsing embedded seed data at process startup --
// there's no request to time out or cancel against, matching
// footprintlib.parseFootprintSource's own unconditional context.Background()
// use for the identical situation.
var noCancelCtx = context.Background()

// Symbol is one hosted library symbol's searchable metadata plus its parsed
// graphics/pins. ID is "Library:Name" -- the same convention real schematic
// files use for a placed instance's lib_id (verified against
// backend/testdata/schematics/complex_hierarchy.kicad_sch, e.g.
// `(lib_id "complex_hierarchy_schlib:GND")`) and the same convention
// footprintlib.Footprint.ID already uses one phase earlier.
type Symbol struct {
	// ID is "Library:Name", e.g. "Device:R", "power:GND".
	ID string
	// Library is the source .kicad_sym file's base name, e.g. "Device".
	Library string
	// Name is the symbol's own name as declared inside the library file
	// (the (symbol "NAME" ...) node's second child), e.g. "R", "GND".
	Name string
	// ReferencePrefix is the symbol's default (property "Reference" ...)
	// value, e.g. "R", "C", "U", "#PWR", "Q" -- the prefix CREATE_SYMBOL's
	// auto-annotation appends a number to (see schsession's annotator).
	ReferencePrefix string
	// Description is the (property "ki_description" ...) value, or "" if
	// absent. Real .kicad_sym files use this property name, not the
	// footprint-file-only "descr" node footprintlib.Footprint reads --
	// verified by direct inspection of /usr/share/kicad/symbols/*.kicad_sym.
	Description string
	// Keywords is the (property "ki_keywords" ...) value split on
	// whitespace, or nil if absent -- real files store one space-separated
	// string, same convention footprintlib.Footprint.Tags already documents
	// for (tags ...).
	Keywords []string
	// IsPower is true if the symbol carries the bare (power) flag --
	// verified present on every entry in power.kicad_sym and absent from
	// Device.kicad_sym's own passives.
	IsPower bool
	// PinCount is the number of (pin ...) nodes found anywhere in the
	// symbol's nested unit sub-blocks (every unit's pins summed, matching
	// footprintlib.Footprint.PadCount's equally simple "count the nodes"
	// metric -- not a substitute for real geometry inspection).
	PinCount int
	// UnitCount is the highest unit number seen among the symbol's nested
	// `<name>_<unit>_<style>` sub-blocks (e.g. 2 for a dual op-amp like
	// LM358, which nests units 1 and 2 plus shared unit-0 graphics) --
	// confirmed against this project's own corpus
	// (complex_hierarchy.kicad_sch's LM358N nests units 0/1/2).
	UnitCount int
	// SourceFile is the embedded-FS-relative path this was parsed from.
	SourceFile string

	// def holds the already-parsed graphics/pins (schview.SymbolDef),
	// reusing schview.ParseSymbolDef exactly -- a placed schematic's own
	// SymbolDef shape and a library file's symbol definition shape are
	// structurally identical (Δ2), so this package parses graphics using
	// the exact same code path the render-only viewer already relies on,
	// rather than a second implementation that could silently drift from
	// it. For a derived symbol (see graphicsSource below) this holds the
	// *resolved* ancestor's graphics, not this symbol's own (empty) ones.
	def *schview.SymbolDef
	// root is the parsed (symbol "Name" ...) subtree exactly as read from
	// the library file -- this symbol's own metadata (properties, in_bom/
	// on_board/power flags), which may or may not include its own graphics.
	// Never mutated in place -- Instantiate always returns a deep clone --
	// so every Symbol in a Library is safe to share, same guarantee
	// footprintlib.Footprint's own root field documents.
	root kicad.Node
	// graphicsSource is the node whose nested `(symbol "Name_U_S" ...)`
	// sub-blocks hold this symbol's real body/pin graphics: root itself for
	// an ordinary symbol, or the resolved ancestor's own root for a
	// "derived" symbol (a real, common KiCad mechanism -- a `(symbol "Name"
	// (extends "Parent") (property ...))` entry with no graphics of its
	// own, reusing Parent's body/pins wholesale; confirmed pervasive in
	// this package's own seed data: 253/370 entries in
	// Amplifier_Operational.kicad_sym and 140/311 in Transistor_BJT.kicad_sym
	// use `(extends ...)`, so this is not a rare edge case to skip).
	// graphicsSourceName is graphicsSource's own bare name (needed because
	// schview.ParseSymbolDef derives its unit-matching prefix from the
	// node's own name, not the possibly-different derived symbol's name).
	graphicsSource     kicad.Node
	graphicsSourceName string
}

// Def returns the symbol's parsed body/pin graphics (rectangles, circles,
// polylines, pins per unit) -- the same shape schview.Schematic.SymbolDefs
// exposes for an already-placed file, so a caller building a placement
// preview (e.g. a symbol-search result's thumbnail) can reuse
// frontend/src/engine/schematic/bake.ts's existing bakeSymbolDefGraphics
// unmodified.
func (s *Symbol) Def() *schview.SymbolDef { return s.def }

// parseSymbolLibSource parses raw .kicad_sym source into a lossless
// *kicad.Document, reusing internal/kicad's lexer/parser/serializer exactly
// as they are -- a .kicad_sym file is the same s-expression grammar as
// every other KiCad file this project reads, confirmed directly against
// /usr/share/kicad/symbols/*.kicad_sym (root head "kicad_symbol_lib", (version
// ...)/(generator ...) same shape as a schematic's own).
func parseSymbolLibSource(filePath, src string) (*kicad.Document, error) {
	doc, err := kicad.ParseAs(noCancelCtx, src, kicad.RootKiCadSymbolLib)
	if err != nil {
		return nil, fmt.Errorf("symbollib: %s: %w", filePath, err)
	}
	return doc, nil
}

// parseSymbolLibFile parses one .kicad_sym file's content into every
// top-level symbol it defines. filePath is the embedded-FS path (e.g.
// "seed/Device.kicad_sym"); the library name is that file's own base name
// with the .kicad_sym suffix stripped -- a library file's content never
// states its own library name either (same fact footprintlib.Footprint's
// doc comment already establishes for .kicad_mod files).
//
// Two passes: the first collects every top-level symbol's raw node by its
// own bare name, since a derived symbol's `(extends "Parent")` target can
// appear later in the file than the symbol referencing it (verified: not
// assumed -- both orderings occur in the real seed files) and resolution
// needs the whole file's names known before it can chase any reference.
func parseSymbolLibFile(filePath, src string) ([]*Symbol, error) {
	doc, err := parseSymbolLibSource(filePath, src)
	if err != nil {
		return nil, err
	}
	root := doc.Root()
	library := strings.TrimSuffix(path.Base(filePath), ".kicad_sym")

	type rawSymbol struct {
		name string
		node kicad.Node
	}
	var raw []rawSymbol
	byName := make(map[string]kicad.Node)
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "symbol" || c.NumChildren() < 2 {
			continue
		}
		if c.ChildAt(1).Kind() != kicad.KindAtom {
			continue
		}
		name := unquote(c.ChildAt(1).Raw())
		raw = append(raw, rawSymbol{name: name, node: c})
		byName[name] = c
	}

	var out []*Symbol
	for _, r := range raw {
		id := library + ":" + r.name
		graphicsNode, graphicsName := resolveGraphicsSource(r.node, r.name, byName, 0)

		def := schview.ParseSymbolDef(library+":"+graphicsName, graphicsNode)
		def.LibID = id // relabel to this symbol's own real identity, not its graphics donor's

		sym := &Symbol{
			ID:                 id,
			Library:            library,
			Name:               r.name,
			SourceFile:         filePath,
			root:               r.node,
			graphicsSource:     graphicsNode,
			graphicsSourceName: graphicsName,
			def:                def,
		}
		if p := findProperty(r.node, "Reference"); p != "" {
			sym.ReferencePrefix = p
		}
		if p := findProperty(r.node, "ki_description"); p != "" {
			sym.Description = p
		}
		if p := findProperty(r.node, "ki_keywords"); p != "" {
			sym.Keywords = strings.Fields(p)
		}
		if pw := r.node.Child("power"); !pw.IsNil() {
			sym.IsPower = true
		}
		for _, pin := range sym.def.Pins {
			sym.PinCount++
			if pin.Unit > sym.UnitCount {
				sym.UnitCount = pin.Unit
			}
		}
		out = append(out, sym)
	}
	return out, nil
}

// resolveGraphicsSource follows a `(extends "Parent")` chain (bounded depth,
// guarding against a malformed cycle no real file has ever shown) to find
// the node whose own nested `(symbol "Name_U_S" ...)` sub-blocks hold the
// real graphics for node -- node itself, if it carries no (extends ...) or
// its target isn't found within this same file (a disclosed gap: every
// extends target in this package's own seed data does resolve within its
// own file, verified directly, so falling back to node's own likely-empty
// sub-blocks here is a defensive default, not a path this seed data
// exercises).
func resolveGraphicsSource(node kicad.Node, name string, byName map[string]kicad.Node, depth int) (kicad.Node, string) {
	if depth > 20 {
		return node, name
	}
	ext := node.Child("extends")
	if ext.IsNil() || ext.NumChildren() < 2 {
		return node, name
	}
	parentName := unquote(ext.ChildAt(1).Raw())
	parentNode, ok := byName[parentName]
	if !ok {
		return node, name
	}
	return resolveGraphicsSource(parentNode, parentName, byName, depth+1)
}

// findProperty returns the value of symbol's own top-level
// `(property "name" "value" ...)` node, or "" if absent -- mirrors the
// (property ...) reading loop schview.parseSymbol already uses for placed
// instances (Reference/Value/Footprint), applied here to a library
// definition's own default values instead.
func findProperty(sym kicad.Node, name string) string {
	for c := range sym.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "property" || c.NumChildren() < 3 {
			continue
		}
		if unquote(c.ChildAt(1).Raw()) == name {
			return unquote(c.ChildAt(2).Raw())
		}
	}
	return ""
}

// unquote strips a leading/trailing '"' pair, if present -- same tiny
// helper schview's own unquote already provides, duplicated here rather
// than exported cross-package for one call site (this package already
// depends on schview for ParseSymbolDef, but keeping string-atom unquoting
// local avoids a second reason to import it).
func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}
