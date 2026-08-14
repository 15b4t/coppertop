package kicad

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
)

// NewUUID returns a fresh random RFC 4122 v4 UUID, lowercase hex,
// hyphenated -- the same shape real corpus files use for both (uuid "...")
// and (tstamp ...) identity values.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10xx
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// IdentityStyle describes how a document expresses a node's identity --
// detected from a real existing node (DetectIdentityStyle), never assumed,
// so a newly created node matches its own document's convention rather
// than guessing KiCad-9's shape onto a KiCad-7 file or vice versa.
type IdentityStyle struct {
	FieldName string // "uuid" or "tstamp"
	Quoted    bool
}

// DetectIdentityStyle inspects root's existing indexed nodes (footprint,
// segment, via) to determine which identity convention this document uses.
// Falls back to quoted "uuid" (KiCad 9's convention) only if the document
// has no indexed node at all to check -- an edge case (a brand-new or
// completely empty board), not the common path.
func DetectIdentityStyle(root *Node) IdentityStyle {
	for _, c := range root.Children {
		if c.Kind != KindList || !fullyIndexedTopLevelKinds[c.Head()] {
			continue
		}
		if idNode := c.Child("uuid"); idNode != nil && len(idNode.Children) >= 2 {
			return IdentityStyle{FieldName: "uuid", Quoted: isQuotedRaw(idNode.Children[1].Raw)}
		}
		if idNode := c.Child("tstamp"); idNode != nil && len(idNode.Children) >= 2 {
			return IdentityStyle{FieldName: "tstamp", Quoted: isQuotedRaw(idNode.Children[1].Raw)}
		}
	}
	return IdentityStyle{FieldName: "uuid", Quoted: true}
}

func isQuotedRaw(raw string) bool {
	return len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"'
}

// identityChild builds the (uuid "...") or (tstamp ...) node for a newly
// created object, matching style.
func identityChild(style IdentityStyle, identity string) *Node {
	raw := identity
	if style.Quoted {
		raw = `"` + identity + `"`
	}
	return &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: style.FieldName},
		{Kind: KindAtom, Raw: raw, Leading: " "},
	}}
}

// NewIdentityNode builds the (uuid "...") or (tstamp ...) node for a newly
// created object, matching style -- an exported wrapper around
// identityChild for callers outside this package (e.g.
// internal/session's CREATE_FOOTPRINT, which needs to assign fresh
// identity both to a placed footprint's own top-level node and to every
// sub-element identity node inside it, architecture Δ1).
func NewIdentityNode(style IdentityStyle, identity string) *Node {
	return identityChild(style, identity)
}

// NewAtNode builds the placement (at X Y) or (at X Y ANGLE) node a newly
// created footprint needs -- verified against real placed footprints
// (backend/testdata/boards/SOURCES.md, medium.kicad_pcb): angle is omitted
// entirely when 0 rather than written as "(at X Y 0)", matching the real
// corpus's own convention (most footprints there carry a bare 2-argument
// (at X Y) when unrotated).
func NewAtNode(x, y, angle float64) *Node {
	if angle == 0 {
		return xyPair("at", x, y)
	}
	return &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: "at"},
		{Kind: KindAtom, Raw: formatNumber(x), Leading: " "},
		{Kind: KindAtom, Raw: formatNumber(y), Leading: " "},
		{Kind: KindAtom, Raw: formatNumber(angle), Leading: " "},
	}}
}

// xyPair builds a two-number child list like (start X Y) or (at X Y).
func xyPair(head string, x, y float64) *Node {
	return &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: head},
		{Kind: KindAtom, Raw: formatNumber(x), Leading: " "},
		{Kind: KindAtom, Raw: formatNumber(y), Leading: " "},
	}}
}

// singleValue builds a one-value child list like (width W) or (net N).
// value is used verbatim (already formatted/quoted by the caller).
func singleValue(head, value string) *Node {
	return &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: head},
		{Kind: KindAtom, Raw: value, Leading: " "},
	}}
}

// layersPair builds a (layers "L1" "L2") child list, as used by via nodes.
func layersPair(layer1, layer2 string) *Node {
	return &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: "layers"},
		{Kind: KindAtom, Raw: `"` + layer1 + `"`, Leading: " "},
		{Kind: KindAtom, Raw: `"` + layer2 + `"`, Leading: " "},
	}}
}

// NewSegment constructs a new (segment ...) node, matching the real,
// verified shape of a copper trace segment (backend/testdata/boards/
// SOURCES.md, medium.kicad_pcb): "(segment (start X Y) (end X Y) (width W)
// (layer L) (net N) (tstamp|uuid ID))", single-line -- this platform's own
// consistent format for newly-created nodes (architecture Δ1: R-DAT-3 only
// requires this platform's own consecutive-revision diffs stay minimal, not
// that new nodes match KiCad's own multi-line pretty-printing convention).
// identity is the server-assigned UUID (Δ1); style comes from
// DetectIdentityStyle.
func NewSegment(startX, startY, endX, endY, width float64, layer string, net int, identity string, style IdentityStyle) *Node {
	return &Node{Kind: KindList, Children: []*Node{
		{Kind: KindAtom, Raw: "segment"},
		xyPair("start", startX, startY),
		xyPair("end", endX, endY),
		singleValue("width", formatNumber(width)),
		singleValue("layer", `"`+layer+`"`),
		singleValue("net", strconv.Itoa(net)),
		identityChild(style, identity),
	}}
}

// NewVia constructs a new (via ...) node, matching the real, verified shape
// (medium.kicad_pcb): "(via (at X Y) (size S) (drill D) (layers "F.Cu"
// "B.Cu") (net N) (tstamp|uuid ID))".
func NewVia(x, y, size, drill float64, layer1, layer2 string, net int, identity string, style IdentityStyle) *Node {
	return &Node{Kind: KindList, Children: []*Node{
		{Kind: KindAtom, Raw: "via"},
		xyPair("at", x, y),
		singleValue("size", formatNumber(size)),
		singleValue("drill", formatNumber(drill)),
		layersPair(layer1, layer2),
		singleValue("net", strconv.Itoa(net)),
		identityChild(style, identity),
	}}
}

// QuoteString encodes s as a KiCad quoted-atom string literal: backslash
// and double-quote are escaped (\\, \"), and a real newline is written as
// the literal two-character escape "\n" -- verified against a real
// multi-line (gr_text "by\n@lucysrausch\n...") node in
// backend/testdata/boards/medium.kicad_pcb, which stores exactly this
// two-character escape rather than a raw newline byte. This is the only
// place this project constructs a quoted atom from arbitrary (not
// UUID/number) text -- every other identityChild/singleValue call site
// passes content that can't contain a quote or backslash.
func QuoteString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return `"` + s + `"`
}

// NewGraphic constructs a new (gr_line ...) board-level graphic node,
// matching the real, verified shape (backend/testdata/boards/
// medium.kicad_pcb): "(gr_line (start X Y) (end X Y) (stroke (width W)
// (type solid)) (layer L) (tstamp|uuid ID))". Board outline editing
// (Edge.Cuts) uses this same constructor -- an outline segment is just a
// gr_line on that layer, the same real file-format fact this project's own
// architecture doc already establishes for the read path (architecture
// §6.3). Curved outlines (gr_arc) are a disclosed, not-yet-built gap here.
func NewGraphic(startX, startY, endX, endY, width float64, layer, identity string, style IdentityStyle) *Node {
	stroke := &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: "stroke"},
		singleValue("width", formatNumber(width)),
		{Kind: KindList, Leading: " ", Children: []*Node{
			{Kind: KindAtom, Raw: "type"},
			{Kind: KindAtom, Raw: "solid", Leading: " "},
		}},
	}}
	return &Node{Kind: KindList, Children: []*Node{
		{Kind: KindAtom, Raw: "gr_line"},
		xyPair("start", startX, startY),
		xyPair("end", endX, endY),
		stroke,
		singleValue("layer", `"`+layer+`"`),
		identityChild(style, identity),
	}}
}

// NewText constructs a new (gr_text ...) board-level text node, matching
// the real, verified shape (medium.kicad_pcb): "(gr_text "TEXT" (at X Y
// [ANGLE]) (layer L) (tstamp|uuid ID) (effects (font (size H H) (thickness
// T))))". text is escaped via QuoteString.
func NewText(text string, x, y, angle float64, layer string, height, thickness float64, identity string, style IdentityStyle) *Node {
	effects := &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: "effects"},
		{Kind: KindList, Leading: " ", Children: []*Node{
			{Kind: KindAtom, Raw: "font"},
			{Kind: KindList, Leading: " ", Children: []*Node{
				{Kind: KindAtom, Raw: "size"},
				{Kind: KindAtom, Raw: formatNumber(height), Leading: " "},
				{Kind: KindAtom, Raw: formatNumber(height), Leading: " "},
			}},
			singleValue("thickness", formatNumber(thickness)),
		}},
	}}
	return &Node{Kind: KindList, Children: []*Node{
		{Kind: KindAtom, Raw: "gr_text"},
		{Kind: KindAtom, Raw: QuoteString(text), Leading: " "},
		NewAtNode(x, y, angle),
		singleValue("layer", `"`+layer+`"`),
		identityChild(style, identity),
		effects,
	}}
}

// ZonePoint is one (xy X Y) vertex of a zone outline or filled-polygon ring.
type ZonePoint struct{ X, Y float64 }

// ptsNode builds a (pts (xy X Y) ...) child list, the real shape both
// (polygon ...) and (filled_polygon ...) use for their point list
// (backend/testdata/boards/medium.kicad_pcb).
func ptsNode(points []ZonePoint) *Node {
	pts := &Node{Kind: KindList, Leading: "\n      ", Children: []*Node{
		{Kind: KindAtom, Raw: "pts"},
	}}
	for _, p := range points {
		pts.Children = append(pts.Children, &Node{Kind: KindList, Leading: "\n        ", Children: []*Node{
			{Kind: KindAtom, Raw: "xy"},
			{Kind: KindAtom, Raw: formatNumber(p.X), Leading: " "},
			{Kind: KindAtom, Raw: formatNumber(p.Y), Leading: " "},
		}})
	}
	pts.Trailing = "\n      "
	return pts
}

// NewZone constructs a new (zone ...) node matching the real, verified
// shape (backend/testdata/boards/medium.kicad_pcb): "(zone (net N)
// (net_name "NAME") (layer "L") (tstamp|uuid ID) (hatch edge H) (priority P)
// (connect_pads MODE (clearance C)) (min_thickness T)
// (filled_areas_thickness no) (fill yes (thermal_gap G)
// (thermal_bridge_width W)) (polygon (pts ...)) (filled_polygon (layer "L")
// (pts ...))*)". connectPadsSolid selects "yes" vs. thermal-relief-default
// (omitted mode atom) for connect_pads, matching the two real forms this
// project's corpus contains. filledRings is zero or more already-stitched
// (keyhole, single-ring) fill regions -- see internal/session's zone
// wiring for how a zonefill.Result's outer+holes regions become these.
func NewZone(net int, netName, layer string, identity string, style IdentityStyle, hatchEdge float64, priority int, connectPadsSolid bool, clearance, minThickness, thermalGap, thermalBridgeWidth float64, outline []ZonePoint, filledRings [][]ZonePoint) *Node {
	connectMode := &Node{Kind: KindList, Leading: " ", Children: []*Node{
		{Kind: KindAtom, Raw: "connect_pads"},
	}}
	if connectPadsSolid {
		connectMode.Children = append(connectMode.Children, &Node{Kind: KindAtom, Raw: "yes", Leading: " "})
	}
	connectMode.Children = append(connectMode.Children, singleValue("clearance", formatNumber(clearance)))

	fill := &Node{Kind: KindList, Leading: "\n    ", Children: []*Node{
		{Kind: KindAtom, Raw: "fill"},
		{Kind: KindAtom, Raw: "yes", Leading: " "},
		singleValue("thermal_gap", formatNumber(thermalGap)),
		singleValue("thermal_bridge_width", formatNumber(thermalBridgeWidth)),
	}}

	polygon := &Node{Kind: KindList, Leading: "\n    ", Children: []*Node{
		{Kind: KindAtom, Raw: "polygon"},
		ptsNode(outline),
	}}
	polygon.Trailing = "\n    "

	zone := &Node{Kind: KindList, Children: []*Node{
		{Kind: KindAtom, Raw: "zone"},
		singleValue("net", strconv.Itoa(net)),
		singleValue("net_name", `"`+netName+`"`),
		singleValue("layer", `"`+layer+`"`),
		identityChild(style, identity),
		{Kind: KindList, Leading: " ", Children: []*Node{
			{Kind: KindAtom, Raw: "hatch"},
			{Kind: KindAtom, Raw: "edge", Leading: " "},
			{Kind: KindAtom, Raw: formatNumber(hatchEdge), Leading: " "},
		}},
		{Kind: KindList, Leading: "\n    ", Children: []*Node{
			{Kind: KindAtom, Raw: "priority"},
			{Kind: KindAtom, Raw: strconv.Itoa(priority), Leading: " "},
		}},
		{Kind: KindList, Leading: "\n    ", Children: connectMode.Children},
		{Kind: KindList, Leading: "\n    ", Children: []*Node{
			{Kind: KindAtom, Raw: "min_thickness"},
			{Kind: KindAtom, Raw: formatNumber(minThickness), Leading: " "},
		}},
		fill,
		polygon,
	}}

	for _, ring := range filledRings {
		fp := &Node{Kind: KindList, Leading: "\n    ", Children: []*Node{
			{Kind: KindAtom, Raw: "filled_polygon"},
			singleValue("layer", `"`+layer+`"`),
		}}
		pts := ptsNode(ring)
		pts.Leading = "\n      "
		fp.Children = append(fp.Children, pts)
		fp.Trailing = "\n    "
		zone.Children = append(zone.Children, fp)
	}
	zone.Trailing = "\n  "
	return zone
}

// AppendChild appends child as root's new last child, matching root's own
// existing per-child indentation convention (copied from the current last
// child's Leading, since KiCad's own top-level children are consistently
// indented the same way) rather than a hardcoded guess. root.Trailing (the
// whitespace between the last child and root's own closing paren) is
// untouched -- it already correctly represents that gap regardless of which
// node is last, so nothing about it needs to change (see serializer.go:
// Leading+content for each child is written before Trailing, so this is the
// entire edit). Falls back to "\n  " only for the degenerate case of a
// board with zero indexed... zero children at all.
func AppendChild(root, child *Node) {
	if len(root.Children) > 0 {
		child.Leading = root.Children[len(root.Children)-1].Leading
	} else {
		child.Leading = "\n  "
	}
	root.Children = append(root.Children, child)
}
