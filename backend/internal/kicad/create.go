package kicad

import (
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // not for security -- a deterministic name-hash, same use case UUIDv5 exists for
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

// NewDeterministicUUID derives a stable RFC 4122 v5-shaped UUID (SHA-1 name
// hash, not NewUUID's random v4) from parentUUID and index. Same inputs
// always produce the same UUID; a different parent or index produces a
// different one.
//
// Exists for CREATE_FOOTPRINT's sub-element (pad/fp_text) identities
// specifically: those were previously assigned via NewUUID at creation
// time and nowhere recorded, so replaying the same CREATE_FOOTPRINT command
// (session.replay.go) regenerated *different* pad UUIDs than the original
// live session produced -- session_commands' own top-level footprint
// identity is recorded and replay-stable, but nothing below it was. That
// silently broke reconstructRevision's byte-for-byte verification
// (cmd/server/handlers.go) for any project containing a session-created
// footprint: fetching a non-checkpoint revision replays the log, hashes
// the result, and gets a mismatch on a board that was never actually
// wrong. Deriving from (parent footprint UUID, sub-element index) instead
// of recording a list in session_commands' params keeps the fix local to
// CreateFootprint's own call site -- no new command schema, no migration
// of already-logged commands, and the index footprintlib.IdentityNodes
// walks in is itself already deterministic (same embedded library source,
// same fixed tree-walk order, every call).
func NewDeterministicUUID(parentUUID string, index int) string {
	h := sha1.New() //nolint:gosec // see doc comment: name-hash, not a security use
	h.Write([]byte(parentUUID))
	h.Write([]byte{0}) // separator: without it, ("ab", 1) and ("a", "b1") could otherwise hash identically
	h.Write([]byte(strconv.Itoa(index)))
	sum := h.Sum(nil)
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x50 // version 5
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
func DetectIdentityStyle(root Node) IdentityStyle {
	return detectIdentityStyleFor(root, fullyIndexedTopLevelKinds)
}

// DetectSchematicIdentityStyle is DetectIdentityStyle's schematic-side
// counterpart -- scans schematicIndexedTopLevelKinds (symbol/wire/
// junction/label/no_connect/text/sheet) instead of the PCB-specific kinds.
// A real bug this distinction fixes: schsession.CreateSymbol originally
// called the PCB-side DetectIdentityStyle directly against a schematic
// document, which (having no footprint/segment/via/zone/gr_line/gr_text
// top-level nodes to find at all) always fell through to the "no indexed
// node to check" default of quoted "uuid" -- verified wrong against a real
// document (backend/testdata/schematics/Arduino_Uno.kicad_sch uses bare,
// unquoted uuid values throughout): a freshly created symbol instance got
// a quoted identity in a file whose own convention is unquoted, which a
// second, independent bug (schview's own uuid fields using Node.Raw()
// instead of AtomValue()) then round-tripped back to the client with the
// literal quote characters still embedded, breaking every subsequent
// MOVE_SYMBOL/ROTATE_SYMBOL/etc. targeting that symbol (NACK
// unknown_target) -- caught by real browser verification, not code review.
func DetectSchematicIdentityStyle(root Node) IdentityStyle {
	return detectIdentityStyleFor(root, schematicIndexedTopLevelKinds)
}

func detectIdentityStyleFor(root Node, kinds map[string]bool) IdentityStyle {
	for c := range root.Children() {
		if c.Kind() != KindList || !kinds[c.Head()] {
			continue
		}
		if idNode := c.Child("uuid"); !idNode.IsNil() && idNode.NumChildren() >= 2 {
			return IdentityStyle{FieldName: "uuid", Quoted: isQuotedRaw(idNode.ChildAt(1).Raw())}
		}
		if idNode := c.Child("tstamp"); !idNode.IsNil() && idNode.NumChildren() >= 2 {
			return IdentityStyle{FieldName: "tstamp", Quoted: isQuotedRaw(idNode.ChildAt(1).Raw())}
		}
	}
	return IdentityStyle{FieldName: "uuid", Quoted: true}
}

func isQuotedRaw(raw string) bool {
	return len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"'
}

// identityChild builds the (uuid "...") or (tstamp ...) node for a newly
// created object, matching style.
func (d *Document) identityChild(style IdentityStyle, identity string) Node {
	return d.identityChildField(" ", style, identity)
}

// NewIdentityNode builds the (uuid "...") or (tstamp ...) node for a newly
// created object, matching style -- an exported wrapper around
// identityChild for callers outside this package (e.g.
// internal/session's CREATE_FOOTPRINT, which needs to assign fresh
// identity both to a placed footprint's own top-level node and to every
// sub-element identity node inside it, architecture Δ1).
func (d *Document) NewIdentityNode(style IdentityStyle, identity string) Node {
	return d.identityChild(style, identity)
}

// NewAtNode builds the placement (at X Y) or (at X Y ANGLE) node a newly
// created footprint needs -- verified against real placed footprints
// (backend/testdata/boards/SOURCES.md, medium.kicad_pcb): angle is omitted
// entirely when 0 rather than written as "(at X Y 0)", matching the real
// corpus's own convention (most footprints there carry a bare 2-argument
// (at X Y) when unrotated). Verified this convention still holds for a
// real 8.0+ footprint's own top-level (at ...) too (not just pre-8.0):
// bitaxeGamma.kicad_pcb line 254, "(at 108.91 81.12)", omits a zero angle
// exactly like medium.kicad_pcb's footprints do -- unlike gr_text's own
// (at ...), see newAtNodeField's alwaysIncludeAngle parameter.
func (d *Document) NewAtNode(x, y, angle float64) Node {
	return d.newAtNodeField(" ", x, y, angle, false)
}

// newAtNodeField is NewAtNode with the resulting node's own Leading taken
// as a parameter -- see xyPairField's doc comment for why this split
// exists. NewText's version-aware shape needs this (its own (at ...)
// child's leading depends on the target document's detected NodeShape,
// unlike a footprint's, which stays hardcoded " ").
//
// alwaysIncludeAngle overrides the default "omit angle when 0" behavior:
// a real, node-kind-AND-version-specific fact, not a blanket 8.0+ rule --
// verified a real 8.0+ footprint's own (at ...) still omits a zero angle
// (bitaxeGamma.kicad_pcb line 254, "(at 108.91 81.12)"), while that SAME
// file's gr_text nodes never omit it (verified across all zero-angle
// gr_text (at ...) nodes in small.kicad_pcb (6), bitaxeGamma.kicad_pcb
// (5), and small_v10.kicad_pcb (6): all 17 write "(at X Y 0)" explicitly,
// none omitted) -- and a real footprint's own
// nested (property "Reference" ... (at -0.03 -1.64 0) ...) sub-field
// ALSO always writes it explicitly (bitaxeGamma.kicad_pcb line 258),
// matching gr_text's convention rather than the parent footprint's own.
// Every real pre-8.0 zero-angle gr_text checked (160 of them, across
// medium/cynthion/gb_cart256k/olimex_rvpc/openctd/virgo.kicad_pcb) omits
// the angle instead, matching the pre-8.0 default. So NewText passes
// shape.Multiline here; NewAtNode (footprint placement, unaffected by
// this fact) always passes false.
func (d *Document) newAtNodeField(leading string, x, y, angle float64, alwaysIncludeAngle bool) Node {
	if angle == 0 && !alwaysIncludeAngle {
		return d.xyPairField(leading, "at", x, y)
	}
	return d.List(leading,
		d.Atom("", "at"),
		d.Atom(" ", formatNumber(x)),
		d.Atom(" ", formatNumber(y)),
		d.Atom(" ", formatNumber(angle)),
	)
}

// xyPairField is xyPair with the resulting list's own Leading (how it
// attaches to its parent) taken as a parameter instead of xyPair's
// hardcoded " " -- the shared implementation NewVia/NewSegment's
// version-aware multi-line branch calls directly. xyPair itself (used
// elsewhere, including every schematic-side constructor in create_sch.go)
// is unchanged and keeps calling this with " ".
func (d *Document) xyPairField(leading, head string, x, y float64) Node {
	return d.List(leading,
		d.Atom("", head),
		d.Atom(" ", formatNumber(x)),
		d.Atom(" ", formatNumber(y)),
	)
}

// xyPair builds a two-number child list like (start X Y) or (at X Y).
func (d *Document) xyPair(head string, x, y float64) Node {
	return d.xyPairField(" ", head, x, y)
}

// fieldList is singleValue with the resulting list's own Leading taken as
// a parameter -- see xyPairField's doc comment for why this split exists.
func (d *Document) fieldList(leading, head, value string) Node {
	return d.List(leading, d.Atom("", head), d.Atom(" ", value))
}

// singleValue builds a one-value child list like (width W) or (net N).
// value is used verbatim (already formatted/quoted by the caller).
func (d *Document) singleValue(head, value string) Node {
	return d.fieldList(" ", head, value)
}

// netFieldLeading builds the (net ...) child for a newly created segment/
// via/zone, matching whichever convention this document's own real
// content already uses: KiCad's pre-v10 numeric (net N), unchanged from
// before this existed, or v10's name-only (net "NAME") (see NetField's
// doc comment) -- namedNets is NetTable.Synthesized(), decided once per
// document at session load, never guessed per call. The resulting list's
// own Leading is taken as a parameter -- see xyPairField's doc comment
// for why this split exists (every caller now needs a version-aware
// leading, so the hardcoded-" " variant this used to wrap was removed as
// dead code rather than kept alongside it).
func (d *Document) netFieldLeading(leading string, net int, netName string, namedNets bool) Node {
	if namedNets {
		return d.fieldList(leading, "net", QuoteString(netName))
	}
	return d.fieldList(leading, "net", strconv.Itoa(net))
}

// layersPairField builds a (layers "L1" "L2") child list, as used by via
// nodes, with the resulting list's own Leading taken as a parameter -- see
// xyPairField's doc comment for why this split exists. Unlike
// xyPair/singleValue/etc., no other caller needs a hardcoded-" " variant
// (layersPair), since via is the only constructor that builds one.
func (d *Document) layersPairField(leading, layer1, layer2 string) Node {
	return d.List(leading,
		d.Atom("", "layers"),
		d.Atom(" ", `"`+layer1+`"`),
		d.Atom(" ", `"`+layer2+`"`),
	)
}

// flatShapeKinds are the top-level kinds DetectNodeShape's own detection
// loop inspects to decide Multiline: via, segment, gr_line, and zone --
// gr_text is deliberately excluded (see below). This used to be via/
// segment only, on the theory that footprint/zone/gr_line/gr_text all have
// "real, verified internal structure that does NOT follow a simple
// single-line/one-field-per-line split" (this comment's own prior text,
// citing medium.kicad_pcb's gr_line wrapping onto a second line right
// after "(end X Y)" even in the pre-8.0/"single-line" family). That's true
// of gr_line and zone's *nested* compound children (gr_line's stroke;
// zone's connect_pads/fill/polygon/filled_polygon) -- NewGraphic/NewZone
// now handle that with their own "forced" sub-shape, see their doc
// comments -- but it is NOT true of each kind's *own* first real field
// (ChildAt(1)): gr_line's (start ...) and zone's (net ...) both flip from
// single-space-attached to newline-attached in exact lockstep with real
// via/segment nodes in the same document, verified across the full corpus
// (medium.kicad_pcb/cynthion/gb_cart256k/olimex_rvpc/openctd/rgb_cbi/virgo,
// all pre-8.0; bitaxeGamma/small.kicad_pcb/small_v10.kicad_pcb, all 8.0+) --
// see node_shape_test.go's per-kind corpus sweep. Widening this map makes
// DetectNodeShape's single document-wide sniff more robust (a document
// with zones/outlines but no via/segment yet still detects correctly)
// without changing its detected value for any existing corpus board.
// gr_text stays excluded: its ChildAt(1) is the inline quoted text atom,
// which stays single-space-attached in EVERY real gr_text checked
// regardless of document family (verified: bitaxeGamma's own
// `(gr_text "BAP"` keeps the text inline exactly like medium.kicad_pcb's
// `(gr_text "CFG"`, only the *next* field's leading differs) -- sniffing
// gr_text via this same ChildAt(1) check would always read Multiline as
// false, an actively wrong signal for an 8.0+ document.
var flatShapeKinds = map[string]bool{"via": true, "segment": true, "gr_line": true, "zone": true}

// NodeShape describes whether a newly created node should render as a
// single space-separated line (KiCad's pre-8.0 convention) or one field
// per line (KiCad 8.0+), and the document's own real per-depth
// indentation unit either way -- detected from real content
// (DetectNodeShape), never assumed, mirroring DetectIdentityStyle's own
// discipline. Originally scoped to via/segment only; NewGraphic/NewText/
// NewZone now consume it too (each documenting its own kind's real
// deviations from the plain binary split -- see their doc comments and
// flatShapeKinds').
type NodeShape struct {
	Multiline bool
	Unit      string
}

// fieldLeading returns the Leading a version-aware constructor's own
// direct field should carry: unchanged " " for the single-line
// convention, or a newline plus depth indentation units for one-field-
// per-line (depth is the field's nesting depth relative to the document
// root -- 2 for a top-level via/segment's own direct fields).
func (s NodeShape) fieldLeading(depth int) string {
	if !s.Multiline {
		return " "
	}
	return "\n" + strings.Repeat(s.Unit, depth)
}

// closeLeading returns the Leading a version-aware constructor's own
// closing paren (its Trailing) should carry: "" for single-line (closes
// immediately after the last field, matching real medium.kicad_pcb vias),
// or a newline plus depth indentation units for one-field-per-line (depth
// is the node's own depth, so its ")" lines up with its own opening
// "(kind" line, matching real bitaxeGamma.kicad_pcb vias).
func (s NodeShape) closeLeading(depth int) string {
	if !s.Multiline {
		return ""
	}
	return "\n" + strings.Repeat(s.Unit, depth)
}

// detectDepthUnit reads the document's own real per-depth indentation unit
// from root's own last top-level child's Leading (e.g. "\n\t" or "\n  "),
// stripped of its leading newline -- the same corpus-verified mechanism
// Track 1's overlay spike validated (docs/spikes/
// track1_overlay_formatting_spike.md §4.2): every 20221018-family board
// indents 2 spaces per depth, every 20240108-and-newer board indents one
// tab, with zero exceptions across the full corpus. Falls back to two
// spaces only when root has no real child at all to sniff from (a
// brand-new/empty board).
func detectDepthUnit(root Node) string {
	last := root.LastChild()
	if last.IsNil() {
		return "  "
	}
	return strings.TrimPrefix(last.Leading(), "\n")
}

// DetectNodeShape inspects one real via, segment, gr_line, or zone node
// (flatShapeKinds) to determine which of the two real shapes this
// document's own content uses -- see flatShapeKinds' doc comment for why
// those four kinds (and not gr_text) are safe to sniff interchangeably.
// Falls back to the single-line convention only if the document has none
// of those four kinds at all to check -- an edge case (a brand-new/empty
// board, or one with none of those object types yet), not the common
// path.
func DetectNodeShape(root Node) NodeShape {
	unit := detectDepthUnit(root)
	for c := range root.Children() {
		if c.Kind() != KindList || !flatShapeKinds[c.Head()] {
			continue
		}
		first := c.ChildAt(1) // ChildAt(0) is the head atom itself
		if first.IsNil() {
			continue
		}
		return NodeShape{Multiline: strings.HasPrefix(first.Leading(), "\n"), Unit: unit}
	}
	return NodeShape{Multiline: false, Unit: unit}
}

// identityChildField is identityChild with the resulting list's own
// Leading taken as a parameter -- see xyPairField's doc comment for why
// this split exists.
func (d *Document) identityChildField(leading string, style IdentityStyle, identity string) Node {
	raw := identity
	if style.Quoted {
		raw = `"` + identity + `"`
	}
	return d.List(leading, d.Atom("", style.FieldName), d.Atom(" ", raw))
}

// NewSegment constructs a new (segment ...) node, matching the real,
// verified shape of a copper trace segment (backend/testdata/boards/
// SOURCES.md): pre-8.0, single-line -- "(segment (start X Y) (end X Y)
// (width W) (layer L) (net N) (tstamp ID))" (medium.kicad_pcb); 8.0+, one
// field per line (bitaxeGamma.kicad_pcb) -- shape comes from
// DetectNodeShape, detected from the document's own real content, not
// assumed (architecture Δ1: R-DAT-3 only requires this platform's own
// consecutive-revision diffs stay minimal, which either shape satisfies
// equally, since neither touches any other node).
// identity is the server-assigned UUID (Δ1); style comes from
// DetectIdentityStyle.
// netName/namedNets select which (net ...) shape to write -- see netField.
func (d *Document) NewSegment(startX, startY, endX, endY, width float64, layer string, net int, netName string, namedNets bool, identity string, style IdentityStyle, shape NodeShape) Node {
	lead := shape.fieldLeading(2)
	n := d.List("",
		d.Atom("", "segment"),
		d.xyPairField(lead, "start", startX, startY),
		d.xyPairField(lead, "end", endX, endY),
		d.fieldList(lead, "width", formatNumber(width)),
		d.fieldList(lead, "layer", `"`+layer+`"`),
		d.netFieldLeading(lead, net, netName, namedNets),
		d.identityChildField(lead, style, identity),
	)
	n.SetTrailing(shape.closeLeading(1))
	return n
}

// NewVia constructs a new (via ...) node, matching the real, verified
// shape: pre-8.0, single-line -- "(via (at X Y) (size S) (drill D) (layers
// "F.Cu" "B.Cu") (net N) (tstamp ID))" (medium.kicad_pcb); 8.0+, one field
// per line (bitaxeGamma.kicad_pcb) -- shape comes from DetectNodeShape, see
// NewSegment's doc comment for the full rationale. netName/namedNets
// select which (net ...) shape to write -- see netField.
func (d *Document) NewVia(x, y, size, drill float64, layer1, layer2 string, net int, netName string, namedNets bool, identity string, style IdentityStyle, shape NodeShape) Node {
	lead := shape.fieldLeading(2)
	n := d.List("",
		d.Atom("", "via"),
		d.xyPairField(lead, "at", x, y),
		d.fieldList(lead, "size", formatNumber(size)),
		d.fieldList(lead, "drill", formatNumber(drill)),
		d.layersPairField(lead, layer1, layer2),
		d.netFieldLeading(lead, net, netName, namedNets),
		d.identityChildField(lead, style, identity),
	)
	n.SetTrailing(shape.closeLeading(1))
	return n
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
// version-aware like NewSegment/NewVia: pre-8.0, "(gr_line (start X Y)
// (end X Y)\n<unit*2>(stroke (width W) (type solid)) (layer L)
// (tstamp|uuid ID))" -- verified against SEVEN independent pre-8.0 corpus
// boards (medium/cynthion/gb_cart256k/olimex_rvpc/openctd/virgo.kicad_pcb,
// plus rgb_cbi.kicad_pcb's own gr_line -- all five wrap onto a second line
// starting at "(stroke ...)" immediately after "(end X Y)", identically);
// 8.0+, fully one field per line including stroke's own children
// (verified against bitaxeGamma.kicad_pcb's real gr_line nodes, e.g.
// lines 31646-31655). shape comes from DetectNodeShape. Unlike via/
// segment, gr_line's own (stroke ...) child is ALWAYS attached on its own
// line at depth 2 -- true in BOTH real conventions, not just the 8.0+ one
// -- so its leading is computed from a forced-Multiline copy of shape
// rather than shape.fieldLeading directly; only stroke's own internal
// content (width/type) and its own closing paren follow shape's real
// Multiline bit, which is where the two conventions actually diverge.
// Board outline editing (Edge.Cuts) uses this same constructor -- an
// outline segment is just a gr_line on that layer, the same real file-
// format fact this project's own architecture doc already establishes for
// the read path (architecture §6.3). Curved outlines (gr_arc) are a
// disclosed, not-yet-built gap here.
func (d *Document) NewGraphic(startX, startY, endX, endY, width float64, layer, identity string, style IdentityStyle, shape NodeShape) Node {
	fieldLead := shape.fieldLeading(2)
	innerLead := shape.fieldLeading(3)
	forced := NodeShape{Multiline: true, Unit: shape.Unit}
	strokeLead := forced.fieldLeading(2)

	stroke := d.List(strokeLead,
		d.Atom("", "stroke"),
		d.fieldList(innerLead, "width", formatNumber(width)),
		d.List(innerLead, d.Atom("", "type"), d.Atom(" ", "solid")),
	)
	stroke.SetTrailing(shape.closeLeading(2))

	n := d.List("",
		d.Atom("", "gr_line"),
		d.xyPairField(fieldLead, "start", startX, startY),
		d.xyPairField(fieldLead, "end", endX, endY),
		stroke,
		d.fieldList(fieldLead, "layer", `"`+layer+`"`),
		d.identityChildField(fieldLead, style, identity),
	)
	n.SetTrailing(shape.closeLeading(1))
	return n
}

// NewText constructs a new (gr_text ...) board-level text node, version-
// aware like NewGraphic: pre-8.0, "(gr_text "TEXT" (at X Y [ANGLE])
// (layer L) (tstamp|uuid ID)\n<unit*2>(effects (font (size H H)
// (thickness T))))\n<unit*1>)" -- verified against SIX independent
// pre-8.0 corpus boards (cynthion/gb_cart256k/medium/olimex_rvpc/openctd/
// virgo.kicad_pcb: every one wraps (effects ...) onto its own second line
// at depth 2 -- the SAME forced depth gr_line's stroke uses, one deeper
// than gr_text's own depth-1 attach to root -- and closes its own final
// paren on a third line back at depth 1, matching gr_text's own opening);
// 8.0+, fully one field per line, with (effects ...) landing at that same
// depth 2 (now simply the natural fieldLeading(2), since Multiline is
// true) alongside (at .../(layer .../(uuid ..., and recursing into
// (font ...) and (size ...) each on their own line too (verified against
// bitaxeGamma.kicad_pcb, e.g. lines 31762-31773) -- so effects's own
// attach point is a single forced-depth-2 leading in BOTH conventions,
// the same "forced" pattern as gr_line's stroke, not actually asymmetric
// between the two conventions as an earlier draft of this comment
// (wrongly) claimed. The quoted text atom itself stays inline with a
// plain " " leading in BOTH conventions (also verified against
// bitaxeGamma: `(gr_text "BAP"` keeps the text on the (gr_text line,
// only what follows moves) -- this is why gr_text is excluded from
// DetectNodeShape's own sniff set, see flatShapeKinds.
//
// angle also gets a real, gr_text-specific override of NewAtNode's
// default "omit when 0" rule: EVERY real 8.0+ gr_text (at ...) node with
// a zero angle across small.kicad_pcb/bitaxeGamma.kicad_pcb/
// small_v10.kicad_pcb (17 of them) writes it explicitly as "(at X Y 0)",
// never omitted -- unlike a footprint's own (at ...), which still omits
// it even in an 8.0+ file (bitaxeGamma.kicad_pcb line 254). Every real
// pre-8.0 gr_text checked (160 zero-angle nodes across six boards) omits
// it, matching NewAtNode's existing default -- see newAtNodeField's
// alwaysIncludeAngle parameter for the full citation.
//
// text is escaped via QuoteString.
func (d *Document) NewText(text string, x, y, angle float64, layer string, height, thickness float64, identity string, style IdentityStyle, shape NodeShape) Node {
	fieldLead := shape.fieldLeading(2)
	innerLead := shape.fieldLeading(3)
	sizeLead := shape.fieldLeading(4)
	forced := NodeShape{Multiline: true, Unit: shape.Unit}
	effectsLead := forced.fieldLeading(2)

	font := d.List(innerLead,
		d.Atom("", "font"),
		d.List(sizeLead,
			d.Atom("", "size"),
			d.Atom(" ", formatNumber(height)),
			d.Atom(" ", formatNumber(height)),
		),
		d.fieldList(sizeLead, "thickness", formatNumber(thickness)),
	)
	font.SetTrailing(shape.closeLeading(3))

	effects := d.List(effectsLead, d.Atom("", "effects"), font)
	effects.SetTrailing(shape.closeLeading(2))

	n := d.List("",
		d.Atom("", "gr_text"),
		d.Atom(" ", QuoteString(text)),
		d.newAtNodeField(fieldLead, x, y, angle, shape.Multiline),
		d.fieldList(fieldLead, "layer", `"`+layer+`"`),
		d.identityChildField(fieldLead, style, identity),
		effects,
	)
	n.SetTrailing(forced.closeLeading(1))
	return n
}

// ZonePoint is one (xy X Y) vertex of a zone outline or filled-polygon ring.
type ZonePoint struct{ X, Y float64 }

// ptsNode builds a (pts (xy X Y) ...) child list, the real shape both
// (polygon ...) and (filled_polygon ...) use for their point list
// (backend/testdata/boards/medium.kicad_pcb: depth 3 relative to zone,
// one (xy X Y) per line at depth 4, matching NewZone's own "forced"
// block-field convention -- pts is always structured this way regardless
// of shape.Multiline, in both real conventions, so it takes a forced-
// Multiline shape unconditionally rather than shape itself.
//
// OQ-1: real 8.0+ zones (verified: bitaxeGamma.kicad_pcb) do NOT put one
// (xy X Y) per line -- they pack multiple points per line up to some real
// KiCad line-width budget (mostly 4 points/line, occasionally 3, 5, or 6
// depending on how many characters the coordinates take -- confirmed NOT
// a fixed point count: 3408 lines carry exactly 4 points, but 586 carry 5
// and 10 carry 6). The exact packing rule (column width? some other
// metric?) was not independently pinned down against the corpus, so this
// project deliberately does NOT replicate it -- newly created zones keep
// one point per line in BOTH conventions. This is not a round-trip
// concern (T-1 only covers files this project didn't create the pts list
// for) and real KiCad reads one-point-per-line back correctly, but it is
// a disclosed, deliberate gap versus a byte-for-byte KiCad-authored 8.0+
// zone. Do not guess the packing rule; verify it independently first if
// this ever needs closing.
func (d *Document) ptsNode(shape NodeShape, points []ZonePoint) Node {
	forced := NodeShape{Multiline: true, Unit: shape.Unit}
	pts := d.List(forced.fieldLeading(3), d.Atom("", "pts"))
	ptLead := forced.fieldLeading(4)
	for _, pt := range points {
		pts.AppendChild(d.xyPairField(ptLead, "xy", pt.X, pt.Y))
	}
	pts.SetTrailing(forced.closeLeading(3))
	return pts
}

// NewZone constructs a new (zone ...) node, version-aware like NewGraphic/
// NewText: pre-8.0, "(zone (net N) (net_name "NAME") (layer "L")
// (tstamp|uuid ID) (hatch edge H)\n<unit*2>(priority P)\n<unit*2>
// (connect_pads MODE (clearance C))\n<unit*2>(min_thickness T)
// (filled_areas_thickness no)\n<unit*2>(fill yes (thermal_gap G)
// (thermal_bridge_width W))\n<unit*2>(polygon (pts ...))\n<unit*2>
// (filled_polygon (layer "L") (pts ...))*\n<unit*1>)" -- verified against
// backend/testdata/boards/medium.kicad_pcb (lines 18304-18364) and
// gb_cart256k.kicad_pcb (lines 2599-2609, a connectPadsSolid=false
// example); 8.0+, the same field ordering but net/net_name/layer/
// identity/hatch/filled_areas_thickness ALSO break onto their own line,
// and connect_pads/fill's own children (clearance/thermal_gap/
// thermal_bridge_width) recurse onto their own line too -- verified
// against bitaxeGamma.kicad_pcb (lines 40194-40224), small.kicad_pcb, and
// small_v10.kicad_pcb's own real zones (all three 8.0+ boards agree).
// Concretely: priority/connect_pads/min_thickness/fill/polygon/
// filled_polygon are attached to zone on their OWN line in BOTH real
// conventions (confirmed identically in all of medium/gb_cart256k
// pre-8.0 and bitaxeGamma/small/small_v10 8.0+) -- that's why this
// function threads a forced-Multiline sub-shape for those specifically,
// the same "forced" pattern NewGraphic/NewText use, while net/net_name/
// layer/identity/hatch/filled_areas_thickness (and connect_pads/fill's
// own inner children) follow shape's real Multiline bit, which is where
// the two conventions actually diverge. filled_polygon's own (layer ...)
// child is ALSO forced (own line in both conventions, verified in the
// same citations above) -- unlike zone's own top-level (layer ...),
// which is conditional. See ptsNode's doc comment for polygon/
// filled_polygon's own (pts ...) list, including OQ-1.
//
// connectPadsSolid selects "yes" vs. thermal-relief-default (omitted mode
// atom) for connect_pads, matching the two real forms this project's
// corpus contains (see gb_cart256k.kicad_pcb line 2600 for a
// connectPadsSolid=false example). filledRings is zero or more already-
// stitched (keyhole, single-ring) fill regions -- see internal/session's
// zone wiring for how a zonefill.Result's outer+holes regions become
// these. namedNets selects the (net ...) shape: pre-v10's separate
// (net N) + (net_name "NAME") sibling pair (unchanged from before this
// existed), or v10's single collapsed (net "NAME") (verified 2026-08-31 --
// v10 drops zone's separate net_name field too, not just the numeric
// code; see NetField's doc comment).
func (d *Document) NewZone(net int, netName, layer string, identity string, style IdentityStyle, hatchEdge float64, priority int, connectPadsSolid bool, clearance, minThickness, thermalGap, thermalBridgeWidth float64, outline []ZonePoint, filledRings [][]ZonePoint, namedNets bool, shape NodeShape) Node {
	topLead := shape.fieldLeading(2)
	innerLead := shape.fieldLeading(3)
	innerClose := shape.closeLeading(2)
	forced := NodeShape{Multiline: true, Unit: shape.Unit}
	blockLead := forced.fieldLeading(2)
	blockClose := forced.closeLeading(2)

	connectMode := d.List(blockLead, d.Atom("", "connect_pads"))
	if connectPadsSolid {
		connectMode.AppendChild(d.Atom(" ", "yes"))
	}
	connectMode.AppendChild(d.fieldList(innerLead, "clearance", formatNumber(clearance)))
	connectMode.SetTrailing(innerClose)

	fill := d.List(blockLead,
		d.Atom("", "fill"),
		d.Atom(" ", "yes"),
		d.fieldList(innerLead, "thermal_gap", formatNumber(thermalGap)),
		d.fieldList(innerLead, "thermal_bridge_width", formatNumber(thermalBridgeWidth)),
	)
	fill.SetTrailing(innerClose)

	polygon := d.List(blockLead, d.Atom("", "polygon"), d.ptsNode(shape, outline))
	polygon.SetTrailing(blockClose)

	zoneChildren := []Node{
		d.Atom("", "zone"),
	}
	if namedNets {
		zoneChildren = append(zoneChildren, d.netFieldLeading(topLead, net, netName, true))
	} else {
		zoneChildren = append(zoneChildren,
			d.fieldList(topLead, "net", strconv.Itoa(net)),
			d.fieldList(topLead, "net_name", `"`+netName+`"`),
		)
	}
	zoneChildren = append(zoneChildren,
		d.fieldList(topLead, "layer", `"`+layer+`"`),
		d.identityChildField(topLead, style, identity),
		d.List(topLead,
			d.Atom("", "hatch"),
			d.Atom(" ", "edge"),
			d.Atom(" ", formatNumber(hatchEdge)),
		),
		d.List(blockLead, d.Atom("", "priority"), d.Atom(" ", strconv.Itoa(priority))),
		connectMode,
		d.List(blockLead, d.Atom("", "min_thickness"), d.Atom(" ", formatNumber(minThickness))),
		// filled_areas_thickness is always "no" in every real zone this
		// project's corpus contains (testdata/boards/medium.kicad_pcb and
		// every other corpus board, verified: grep never finds "yes")
		// -- verified as a REAL, previously-undisclosed gap: this node was
		// documented in this very function's own doc comment above but
		// never actually emitted, and its absence is not cosmetic. Real
		// KiCad/kicad-cli treats an omitted filled_areas_thickness as
		// license to apply ADDITIONAL processing to the stored
		// filled_polygon (an inward/outward adjustment on the order of
		// min_thickness/2) before using it for DRC clearance checks --
		// confirmed directly: a real DRC run against a zone missing this
		// node measured ~0.075mm less actual clearance around an obstacle
		// than the same exact filled_polygon points measured with this
		// node present (create_zone_drc_test.go's own investigation notes,
		// ISS-02 Fix 5) -- a real, silent clearance-verification gap for
		// EVERY zone this project has ever created, not specific to any
		// one obstacle shape. Shares min_thickness's own line in the
		// pre-8.0 shape (a single leading space, matching the corpus's
		// own real pretty-printing exactly); gets its own line in 8.0+
		// (verified against bitaxeGamma/small/small_v10, all three).
		// OQ-2: real KiCad 10 (small_v10.kicad_pcb) omits this node
		// entirely for a v10-native zone rather than emitting "no" -- not
		// fixed here (a field-presence question, not this function's
		// single-line-vs-multiline scope); flagged since namedNets==true
		// is the same signal that would gate it.
		d.List(topLead, d.Atom("", "filled_areas_thickness"), d.Atom(" ", "no")),
		fill,
		polygon,
	)
	zone := d.List("", zoneChildren...)

	for _, ring := range filledRings {
		fp := d.List(blockLead,
			d.Atom("", "filled_polygon"),
			d.fieldList(forced.fieldLeading(3), "layer", `"`+layer+`"`),
		)
		fp.AppendChild(d.ptsNode(shape, ring))
		fp.SetTrailing(blockClose)
		zone.AppendChild(fp)
	}
	zone.SetTrailing(forced.closeLeading(1))
	return zone
}

// AppendTopLevel appends child as root's new last child, matching root's own
// existing per-child indentation convention (copied from the current last
// child's Leading, since KiCad's own top-level children are consistently
// indented the same way) rather than a hardcoded guess. root.Trailing (the
// whitespace between the last child and root's own closing paren) is
// untouched -- it already correctly represents that gap regardless of which
// node is last, so nothing about it needs to change (see serializer.go:
// Leading+content for each child is written before Trailing, so this is the
// entire edit). Falls back to "\n  " only for the degenerate case of a
// board with zero indexed... zero children at all.
//
// Named AppendTopLevel rather than AppendChild since the arena refactor: the
// plain structural append is now Node.AppendChild, and this is the
// indentation-matching top-level variant built on top of it.
func AppendTopLevel(root, child Node) {
	if last := root.LastChild(); !last.IsNil() {
		child.SetLeading(last.Leading())
	} else {
		child.SetLeading("\n  ")
	}
	root.AppendChild(child)
}
