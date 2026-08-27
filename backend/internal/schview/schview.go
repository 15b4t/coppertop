// Package schview is the Phase 2 `.kicad_sch` format spike
// (docs/plan/phase_02.md §8 item 1). It walks a parsed schematic tree and
// extracts symbols, wires, junctions, and hierarchical sheets, using
// internal/kicad's existing lossless S-expression lexer/parser/serializer
// completely unmodified (docs/architecture/phase_01.md §5.2).
//
// This is intentionally small and read-oriented -- a spike deliverable, not
// a production schematic engine. It does not mutate anything, has no
// protocol surface, and does not touch internal/kicad, internal/ws, or
// internal/session. See docs/spikes/phase02_kicad_sch_spike.md for the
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
// confirming the grammar-level half of docs/architecture/phase_03.md Δ1's
// hypothesis. The root list's head is the only difference the grammar sees,
// so kicad.ParseAs handles it directly with no shimming of the source bytes;
// this package's earlier 10-byte "(kicad_sch" -> "(kicad_pcb" prefix swap
// existed only because kicad.Parse hardcoded the board's root head, and is
// gone.
func ParseSource(ctx context.Context, src string) (*kicad.Document, error) {
	doc, err := kicad.ParseAs(ctx, src, kicad.RootKiCadSch)
	if err != nil {
		return nil, fmt.Errorf("schview: %w", err)
	}
	return doc, nil
}

// InstancePath is one entry of an `(instances (project "name" (path
// "/uuid/uuid" ...)))` block. Both symbols and sheets carry this shape
// (architecture/phase_03.md Δ4's UUID-path question); symbol paths carry a
// (reference)/(unit) pair, sheet paths carry a (page) instead. Both are
// represented here uniformly, with the unused field left zero.
type InstancePath struct {
	Project   string
	Path      string // "/" or "/<sheet-uuid>[/<sheet-uuid>...]"
	Page      string // sheet instances only
	Reference string // symbol instances only
	Unit      int    // symbol instances only
}

// Symbol is one placed `(symbol (lib_id ...) ...)` instance.
type Symbol struct {
	UUID      string
	LibID     string
	X, Y      float64
	Angle     float64
	Mirror    string // "x", "y", or "" if absent
	Unit      int
	Reference string
	Value     string
	Footprint string
	Instances []InstancePath
}

// Wire is a two-point `(wire (pts (xy ..) (xy ..)) ...)` segment. Real
// files can carry more than two points per wire in principle; this spike's
// corpus only exercises two-point wires (verified below, not assumed), so
// only the first and last point are kept -- WireAllPoints exists for a
// caller that needs every point.
type Wire struct {
	UUID           string
	X1, Y1, X2, Y2 float64
	PointCount     int // total (xy ..) points actually present, for callers that need to know if >2 was seen
}

// Junction is a `(junction (at x y) ...)` node.
type Junction struct {
	UUID string
	X, Y float64
}

// Sheet is a `(sheet (at x y) (size w h) ...)` hierarchical sheet
// placeholder -- the node a parent schematic uses to embed a child
// .kicad_sch file.
type Sheet struct {
	UUID      string
	Name      string // (property "Sheetname" ...)
	File      string // (property "Sheetfile" ...)
	X, Y      float64
	W, H      float64
	Instances []InstancePath
}

// Schematic is this spike's extracted view of one parsed .kicad_sch file.
type Schematic struct {
	Version   string
	Generator string
	UUID      string // this file's own root (uuid ...) -- the sheet's own identity

	LibSymbolIDs []string // keys of this file's embedded (lib_symbols ...) cache
	Symbols      []Symbol
	Wires        []Wire
	Junctions    []Junction
	Sheets       []Sheet

	// RootSheetInstances is the top-level (sheet_instances ...) block --
	// a direct list of (path (page ..)) entries, no (project ..) wrapper.
	// This is a different shape from the per-symbol/per-sheet (instances
	// (project ..)) blocks below it; see the spike report for why.
	RootSheetInstances []InstancePath

	// UnresolvedLibIDs lists every placed Symbol.LibID that does NOT
	// appear as a key in this same file's own LibSymbolIDs. Empty on every
	// real file this spike checked -- see the spike report's answer to
	// architecture/phase_03.md Δ2 (embedded-cache resolution, not a
	// separate sym-lib-table lookup, at least for rendering an
	// already-saved file).
	UnresolvedLibIDs []string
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
		sch.UUID = u.ChildAt(1).Raw()
	}

	libSet := make(map[string]bool)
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
		s.UUID = uid.ChildAt(1).Raw()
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
		w.UUID = uid.ChildAt(1).Raw()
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
		j.UUID = uid.ChildAt(1).Raw()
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
		sh.UUID = uid.ChildAt(1).Raw()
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
