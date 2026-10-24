package view

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// GeometryBuffers holds every per-footprint geometry buffer Project builds
// alongside BoardLoadMeta. Pads and Silk must come from the same Project
// call whose FootprintMeta.PadRange/SilkRange index into them -- they are
// not independent extractions like Traces/Vias/Arcs/Graphics (buffers.go),
// because each footprint's records must land contiguously in file-walk
// order for those ranges to be correct.
type GeometryBuffers struct {
	Pads      []float32 // stride 12, see RolePads
	Silk      []float32 // stride 6, see RoleSilk
	Courtyard []float32 // stride 6, see RoleCourtyard
}

// Project builds the metadata half of BOARD_LOAD_META from a parsed
// document: source info, layers, nets, footprint metadata (including real
// pads/silk/bbox/texts), board texts, and warnings. The zone_fill buffers
// and their Zone entries are built by the caller from ZoneFills
// (buffers.go), since each filled_polygon becomes its own buffer_id and
// the caller owns buffer-id assignment for the whole BOARD_LOAD (see
// ws/router.go).
func Project(doc *kicad.Document, nt *kicad.NetTable) (BoardLoadMeta, GeometryBuffers) {
	return ProjectIdentified(doc, nt, nil)
}

// ProjectIdentified is Project with the footprints' wire identities
// supplied by the caller (a live session's own id map, so derived-path ids
// stay stable across deletes -- see session.Session.NodeIdentities). A nil
// ids derives them from the document's current shape, which is only safe
// for a document that has never had a child removed.
func ProjectIdentified(doc *kicad.Document, nt *kicad.NetTable, ids map[kicad.Node]string) (BoardLoadMeta, GeometryBuffers) {
	root := doc.Root()

	meta := BoardLoadMeta{
		Type:            "BOARD_LOAD_META",
		ProtocolVersion: 2,
		Source:          projectSource(root),
		Layers:          projectLayers(root),
		Nets:            nt.Names(),
	}
	var geo GeometryBuffers

	// byNode gives every footprint its wire-visible id the same way
	// kicad.BuildIndex/BuildFullIndex resolve it server-side: a real
	// (uuid ...)/(tstamp ...) value when the footprint has one and it's
	// unique among root's children, a derived-path fallback otherwise (see
	// kicad.ResolveTopLevelIdentities). Without this, a footprint with no
	// native identity (a real, corpus-confirmed case -- see
	// backend/testdata/boards/SOURCES.md's filmscanner.kicad_pcb entry)
	// would be sent to the client with an empty UUID: visible on the
	// board but never selectable/movable, since the client would have
	// nothing valid to send back in a MOVE_COMPONENT/EDIT_OBJECT/
	// DELETE_OBJECT command. Computed once per Project call, not per
	// footprint, to stay O(n) over root's children rather than O(n²).
	byNode := ids
	if byNode == nil {
		_, byNode = kicad.ResolveTopLevelIdentities(root, func(n kicad.Node) bool {
			return n.Kind() == kicad.KindList && n.Head() == "footprint"
		})
	}

	refCounts := map[string]int{}
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "footprint" {
			continue
		}
		fm := projectFootprint(c, byNode[c], &geo, nt)
		meta.Footprints = append(meta.Footprints, fm)
		if fm.Ref != "" {
			refCounts[fm.Ref]++
		}
	}

	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "gr_text" {
			continue
		}
		if item, ok := textItem(c, ""); ok {
			meta.BoardTexts = append(meta.BoardTexts, item)
		}
	}

	for ref, n := range refCounts {
		if n > 1 {
			meta.Warnings = append(meta.Warnings, Warning{
				Code:   "DUPLICATE_REF",
				Detail: fmt.Sprintf("%s appears %d times", ref, n),
			})
		}
	}

	// A nil Go slice marshals to JSON `null`, not `[]` -- and the frontend
	// calls .find()/.map()/for-of on every one of these without a
	// null-check, since its TypeScript type says they're always arrays.
	// Real bug this caught: small.kicad_pcb's MountingHole footprints have
	// no visible reference/value text, so meta.Footprints[i].Texts stayed
	// nil, and a real browser session crashed on fp.texts.find(...).
	if meta.Footprints == nil {
		meta.Footprints = []FootprintMeta{}
	}
	if meta.BoardTexts == nil {
		meta.BoardTexts = []TextItem{}
	}
	if meta.Warnings == nil {
		meta.Warnings = []Warning{}
	}
	if meta.Layers == nil {
		meta.Layers = []Layer{}
	}

	return meta, geo
}

func projectSource(root kicad.Node) Source {
	src := Source{Units: "mm", YAxis: "down"}
	if v := root.Child("version"); !v.IsNil() && v.NumChildren() >= 2 {
		src.KicadVersion = v.ChildAt(1).Raw()
	}
	if g := root.Child("generator"); !g.IsNil() && g.NumChildren() >= 2 {
		src.Generator = kicad.AtomValue(g.ChildAt(1))
	}
	return src
}

func projectLayers(root kicad.Node) []Layer {
	layersNode := root.Child("layers")
	if layersNode.IsNil() {
		return nil
	}
	var out []Layer
	for c := range layersNode.Children() {
		if c.Kind() != kicad.KindList || c.NumChildren() < 3 {
			continue
		}
		id, err := strconv.Atoi(c.ChildAt(0).Raw())
		if err != nil {
			continue
		}
		out = append(out, Layer{
			ID:   id,
			Name: kicad.AtomValue(c.ChildAt(1)),
			Type: c.ChildAt(2).Raw(),
		})
	}
	return out
}

// id is fp's wire-visible identity, already resolved by the caller via
// kicad.ResolveTopLevelIdentities -- kicad.FootprintUUID(fp)'s native-only
// value with no fallback for a footprint that has none (see Project's own
// doc comment on byNode for why that matters).
func projectFootprint(fp kicad.Node, id string, geo *GeometryBuffers, nt *kicad.NetTable) FootprintMeta {
	fm := FootprintMeta{UUID: id, Locked: kicad.FootprintLocked(fp)}

	if l := fp.Child("layer"); !l.IsNil() && l.NumChildren() >= 2 {
		fm.Layer = kicad.AtomValue(l.ChildAt(1))
		fm.Flipped = strings.HasPrefix(fm.Layer, "B.")
	}

	fm.Ref, fm.Value = FootprintRefValue(fp)

	if x, y, angle, err := kicad.AtPosition(fp); err == nil {
		fm.Pos = [3]float64{x, y, angle}
	}

	padStart := len(geo.Pads) / 12
	fm.PadNumbers = extractPads(fp, &geo.Pads, nt)
	fm.PadRange = [2]int{padStart, padStart + len(fm.PadNumbers)}

	silkStart := len(geo.Silk) / 6
	extractSilk(fp, &geo.Silk)
	fm.SilkRange = [2]int{silkStart, len(geo.Silk) / 6}

	courtyardStart := len(geo.Courtyard) / 6
	extractCourtyard(fp, &geo.Courtyard)
	fm.CourtyardRange = [2]int{courtyardStart, len(geo.Courtyard) / 6}

	fm.BBox = footprintBBox(fp, fm.Pos[0], fm.Pos[1], fm.Pos[2])
	fm.Texts = footprintTexts(fp)

	// See Project's own nil-slice note: a footprint with every text hidden
	// (real case: small.kicad_pcb's MountingHole footprints) or zero pads
	// must still marshal `"texts": []`/`"pad_numbers": []`, not `null`.
	if fm.Texts == nil {
		fm.Texts = []TextItem{}
	}
	if fm.PadNumbers == nil {
		fm.PadNumbers = []string{}
	}

	return fm
}

// extractPads appends every (pad ...) child's geometry to *pads (stride 12,
// see RolePads) in file order and returns their pad numbers in the same
// order, so PadRange/PadNumbers on the caller's FootprintMeta line up
// record-for-record. Coordinates are the pad's own local (at ...), i.e.
// relative to the footprint origin, unrotated -- matching Silk and the
// spec's local_x/local_y contract; the client applies the footprint's
// world transform (see docs/architecture/frontend-rendering-and-ui.md's
// "The rendering model (unchanged since Phase 1, still correct)").
func extractPads(fp kicad.Node, pads *[]float32, nt *kicad.NetTable) []string {
	var numbers []string
	for p := range fp.Children() {
		if p.Kind() != kicad.KindList || p.Head() != "pad" {
			continue
		}
		if p.NumChildren() < 2 {
			continue
		}
		size := p.Child("size")
		if size.IsNil() || size.NumChildren() < 3 {
			continue
		}
		x, y, angle := readAt(p)
		shape := padShapeEnum(padShapeToken(p))
		drillD, drillOffX, drillOffY := padDrill(p)
		rr := 0.0
		if shape == PadShapeRoundRect {
			if r := p.Child("roundrect_rratio"); !r.IsNil() && r.NumChildren() >= 2 {
				rr = parseFloat(r.ChildAt(1))
			}
		}
		*pads = append(*pads,
			float32(x), float32(y),
			float32(parseFloat(size.ChildAt(1))), float32(parseFloat(size.ChildAt(2))),
			float32(shape), float32(angle),
			float32(nt.Code(p.Child("net"))),
			float32(drillD), float32(drillOffX), float32(drillOffY),
			float32(padLayerMask(p)),
			float32(rr),
		)
		numbers = append(numbers, kicad.AtomValue(p.ChildAt(1)))
	}
	return numbers
}

// padShapeToken returns a pad's shape keyword, e.g. "roundrect". A (pad ...)
// node's fixed leading positional atoms are number, type ("smd",
// "thru_hole", "np_thru_hole"), then shape; "locked" may optionally follow
// the shape (verified against real corpus pads, both with and without
// "locked").
func padShapeToken(p kicad.Node) string {
	if p.NumChildren() < 4 {
		return ""
	}
	return p.ChildAt(3).Raw()
}

// padShapeEnum maps a pad shape keyword to the closed PadShape enum. Verified
// against real corpus pads: rect, circle, oval, roundrect and custom all
// appear in backend/testdata/boards/medium.kicad_pcb. "trapezoid" is not
// present in either corpus file -- it is still mapped, on the strength of
// being the exact enum member name the spec itself already commits to, but
// is unverified against real pad data.
func padShapeEnum(token string) PadShape {
	switch token {
	case "rect":
		return PadShapeRect
	case "circle":
		return PadShapeCircle
	case "oval":
		return PadShapeOval
	case "roundrect":
		return PadShapeRoundRect
	case "trapezoid":
		return PadShapeTrapezoid
	case "custom":
		return PadShapeCustom
	default:
		return PadShapeRect
	}
}

// padDrill reads a pad's (drill d [(offset x y)]) child. Verified against
// real corpus pads for the diameter; no real pad in either corpus file has
// an (offset ...) child, so that part defaults to 0,0 rather than guessing
// its shape -- KiCad's own docs describe an oval/offset drill form this
// project has no real example of yet.
func padDrill(p kicad.Node) (d, offX, offY float64) {
	drill := p.Child("drill")
	if drill.IsNil() || drill.NumChildren() < 2 {
		return 0, 0, 0
	}
	d, _ = strconv.ParseFloat(drill.ChildAt(1).Raw(), 64)
	if off := drill.Child("offset"); !off.IsNil() && off.NumChildren() >= 3 {
		offX = parseFloat(off.ChildAt(1))
		offY = parseFloat(off.ChildAt(2))
	}
	return d, offX, offY
}

// padLayerMask maps a pad's (layers ...) to the layer_mask bitmask. Follows the
// convention already committed to by Vias (buffers.go): each named case is
// its own bit (F.Cu=1, B.Cu=2, inner=4, all-copper=8), not additive
// front+back bits. Verified against real corpus pads: SMD pads list
// "F.Cu"/"B.Cu" specifically; through-hole pads list the wildcard "*.Cu".
// No real pad in either corpus file targets a specific inner layer, so the
// inner-copper bit is set on the general ".Cu" suffix fallback, unverified
// against a real inner-layer pad.
func padLayerMask(p kicad.Node) int {
	layers := p.Child("layers")
	if layers.IsNil() {
		return 0
	}
	for c := range layers.ChildrenFrom(1) {
		switch kicad.AtomValue(c) {
		case "*.Cu":
			return 8
		case "F.Cu":
			return 1
		case "B.Cu":
			return 2
		}
	}
	for c := range layers.ChildrenFrom(1) {
		if strings.HasSuffix(kicad.AtomValue(c), ".Cu") {
			return 4
		}
	}
	return 0
}

// extractLayeredSegments appends every "F.<suffix>"/"B.<suffix>"-layer line
// segment belonging to fp to *buf (stride 6: local_x1,y1,x2,y2,width,
// layer_mask), in local footprint coordinates, tagged with which side
// matched (1=front, 2=back -- see layerSideMask). Verified against real
// corpus footprints: (fp_line ...) contributes one segment directly;
// (fp_poly (pts ...) ...) is a closed ring, decomposed into one segment per
// edge (including the closing edge back to the first point); (fp_circle
// (center ...) (end ...) ...) has no straight-segment representation at
// all, so it is flattened into a fixed polygon the same way Graphics
// flattens board-outline arcs (maxChordErrorMM's stated 0.01mm chord
// tolerance). Shared by extractSilk (".SilkS") and extractCourtyard
// (".CrtYd") so the two decompositions can't drift apart -- fab/user-layer
// graphics still aren't extracted this way at all (disclosed gap, see
// RealLayerId's frontend doc comment).
func extractLayeredSegments(fp kicad.Node, buf *[]float32, suffix string) {
	for c := range fp.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "fp_line":
			mask := layerSideMask(c, suffix)
			if mask == 0 {
				continue
			}
			start, end := c.Child("start"), c.Child("end")
			if start.IsNil() || end.IsNil() || start.NumChildren() < 3 || end.NumChildren() < 3 {
				continue
			}
			appendLayerSegment(buf,
				parseFloat(start.ChildAt(1)), parseFloat(start.ChildAt(2)),
				parseFloat(end.ChildAt(1)), parseFloat(end.ChildAt(2)),
				strokeWidth(c), mask)
		case "fp_poly":
			mask := layerSideMask(c, suffix)
			if mask == 0 {
				continue
			}
			pts := polyPoints(c.Child("pts"))
			w := strokeWidth(c)
			for i := 0; i < len(pts); i++ {
				j := (i + 1) % len(pts)
				appendLayerSegment(buf, pts[i].x, pts[i].y, pts[j].x, pts[j].y, w, mask)
			}
		case "fp_circle":
			mask := layerSideMask(c, suffix)
			if mask == 0 {
				continue
			}
			center, end := c.Child("center"), c.Child("end")
			if center.IsNil() || end.IsNil() || center.NumChildren() < 3 || end.NumChildren() < 3 {
				continue
			}
			cp := point{parseFloat(center.ChildAt(1)), parseFloat(center.ChildAt(2))}
			radius := math.Hypot(parseFloat(end.ChildAt(1))-cp.x, parseFloat(end.ChildAt(2))-cp.y)
			pts := flattenCircle(cp, radius)
			w := strokeWidth(c)
			for i := 0; i+1 < len(pts); i++ {
				appendLayerSegment(buf, pts[i].x, pts[i].y, pts[i+1].x, pts[i+1].y, w, mask)
			}
		}
	}
}

func extractSilk(fp kicad.Node, silk *[]float32) {
	extractLayeredSegments(fp, silk, "SilkS")
}

// extractCourtyard appends every F.CrtYd/B.CrtYd segment belonging to fp to
// *courtyard (stride 6, see RoleCourtyard) -- the same real geometry
// courtyardPoints already reads for bbox math, now also captured as real
// per-side segments so the client can render (and independently toggle)
// the actual courtyard polygon instead of a synthetic bounding-box
// rectangle. courtyardPoints itself is unchanged; this is an additional,
// separate extraction, not a replacement.
func extractCourtyard(fp kicad.Node, courtyard *[]float32) {
	extractLayeredSegments(fp, courtyard, "CrtYd")
}

func appendLayerSegment(buf *[]float32, x1, y1, x2, y2, width float64, layerMask int) {
	*buf = append(*buf, float32(x1), float32(y1), float32(x2), float32(y2), float32(width), float32(layerMask))
}

// layerSideMask reads n's own (layer ...) child and returns 1 if it's
// exactly "F.<suffix>", 2 if exactly "B.<suffix>", or 0 otherwise (no
// match, or n has no (layer ...) child at all -- true for most fp children,
// e.g. (pad ...) carries (layers ...) instead, a different key). Exact
// match rather than a HasSuffix check: real KiCad only ever emits the F./B.
// forms for .SilkS/.CrtYd (no inner-layer silk or courtyard exists), so
// this is equivalent to the old suffix check while also directly producing
// the same front/back mask convention pads/segments/vias already use (1
// front, 2 back), instead of a separate bool a caller would still have to
// turn into a side somehow.
func layerSideMask(n kicad.Node, suffix string) int {
	l := n.Child("layer")
	if l.IsNil() || l.NumChildren() < 2 {
		return 0
	}
	switch kicad.AtomValue(l.ChildAt(1)) {
	case "F." + suffix:
		return 1
	case "B." + suffix:
		return 2
	default:
		return 0
	}
}

func polyPoints(pts kicad.Node) []point {
	if pts.IsNil() {
		return nil
	}
	var out []point
	for c := range pts.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "xy" || c.NumChildren() < 3 {
			continue
		}
		out = append(out, point{parseFloat(c.ChildAt(1)), parseFloat(c.ChildAt(2))})
	}
	return out
}

// readAt reads a generic (at x y [angle]) child, defaulting a missing angle
// to 0 -- the same elision convention kicad.AtPosition documents for
// footprints, reused here for pads, which carry the identical (at ...)
// shape.
func readAt(n kicad.Node) (x, y, angle float64) {
	at := n.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return 0, 0, 0
	}
	x = parseFloat(at.ChildAt(1))
	y = parseFloat(at.ChildAt(2))
	if at.NumChildren() >= 4 {
		angle = parseFloat(at.ChildAt(3))
	}
	return x, y, angle
}

// footprintBBox computes a world-space axis-aligned bounding box
// (FootprintMeta.BBox is world-space, comparable to Pos) from the
// footprint's courtyard if it has one, else its pad and silk extents.
// The local points are rotated CCW on screen by angle (Y axis down, so
// +x maps to -y at 90 degrees) then translated by (x,y). A back-side
// footprint is not mirrored here: the file already stores its coordinates
// flipped (kicad.Flip), verified against kicad-cli's drill output. This is
// the same transform as the frontend's transform.ts localToWorld.
func footprintBBox(fp kicad.Node, x, y, angle float64) [4]float64 {
	pts := courtyardPoints(fp)
	if len(pts) == 0 {
		pts = padAndSilkPoints(fp)
	}
	if len(pts) == 0 {
		return [4]float64{x, y, x, y}
	}

	rad := angle * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		wx := x + p.x*cos + p.y*sin
		wy := y - p.x*sin + p.y*cos
		minX, maxX = math.Min(minX, wx), math.Max(maxX, wx)
		minY, maxY = math.Min(minY, wy), math.Max(maxY, wy)
	}
	return [4]float64{minX, minY, maxX, maxY}
}

// courtyardPoints returns every point on fp's F.CrtYd/B.CrtYd graphics
// (fp_line and fp_poly; fp_circle's bounding points, via flattenCircle).
// Verified present in both corpus files (154 courtyard fp_line/fp_poly
// points in small.kicad_pcb, 50 in medium.kicad_pcb).
func courtyardPoints(fp kicad.Node) []point {
	var out []point
	for c := range fp.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		l := c.Child("layer")
		if l.IsNil() || l.NumChildren() < 2 || !strings.HasSuffix(kicad.AtomValue(l.ChildAt(1)), ".CrtYd") {
			continue
		}
		switch c.Head() {
		case "fp_line":
			if s, e := c.Child("start"), c.Child("end"); !s.IsNil() && !e.IsNil() && s.NumChildren() >= 3 && e.NumChildren() >= 3 {
				out = append(out, point{parseFloat(s.ChildAt(1)), parseFloat(s.ChildAt(2))})
				out = append(out, point{parseFloat(e.ChildAt(1)), parseFloat(e.ChildAt(2))})
			}
		case "fp_poly":
			out = append(out, polyPoints(c.Child("pts"))...)
		case "fp_circle":
			if center, end := c.Child("center"), c.Child("end"); !center.IsNil() && !end.IsNil() &&
				center.NumChildren() >= 3 && end.NumChildren() >= 3 {
				cp := point{parseFloat(center.ChildAt(1)), parseFloat(center.ChildAt(2))}
				r := math.Hypot(parseFloat(end.ChildAt(1))-cp.x, parseFloat(end.ChildAt(2))-cp.y)
				out = append(out, point{cp.x - r, cp.y - r}, point{cp.x + r, cp.y + r})
			}
		}
	}
	return out
}

// padAndSilkPoints is the fallback bbox source (see
// docs/architecture/frontend-rendering-and-ui.md's "The rendering model
// (unchanged since Phase 1, still correct)" on why a footprint's bbox
// must be recomputed rather than cached) when fp has no
// courtyard: every pad's four corners (using its half-size envelope,
// ignoring local pad rotation for this coarse purpose) plus every silk
// line's endpoints.
func padAndSilkPoints(fp kicad.Node) []point {
	var out []point
	for p := range fp.Children() {
		if p.Kind() != kicad.KindList || p.Head() != "pad" {
			continue
		}
		size := p.Child("size")
		if size.IsNil() || size.NumChildren() < 3 {
			continue
		}
		x, y, _ := readAt(p)
		hw, hh := parseFloat(size.ChildAt(1))/2, parseFloat(size.ChildAt(2))/2
		out = append(out,
			point{x - hw, y - hh}, point{x + hw, y - hh},
			point{x - hw, y + hh}, point{x + hw, y + hh},
		)
	}
	var silk []float32
	extractSilk(fp, &silk)
	for i := 0; i+4 <= len(silk); i += 5 {
		out = append(out, point{float64(silk[i]), float64(silk[i+1])}, point{float64(silk[i+2]), float64(silk[i+3])})
	}
	return out
}

// footprintTexts extracts a footprint's reference/value/user text items in
// local coordinates (FootprintMeta.Texts). Hidden text ((hide yes),
// verified present in small.kicad_pcb) is skipped since it never renders.
func footprintTexts(fp kicad.Node) []TextItem {
	var out []TextItem
	for c := range fp.Children() {
		if c.Kind() != kicad.KindList || c.NumChildren() < 3 {
			continue
		}
		var kind, text string
		switch c.Head() {
		case "property":
			switch kicad.AtomValue(c.ChildAt(1)) {
			case "Reference":
				kind, text = "reference", kicad.AtomValue(c.ChildAt(2))
			case "Value":
				kind, text = "value", kicad.AtomValue(c.ChildAt(2))
			default:
				continue
			}
		case "fp_text":
			switch kicad.AtomValue(c.ChildAt(1)) {
			case "reference":
				kind, text = "reference", kicad.AtomValue(c.ChildAt(2))
			case "value":
				kind, text = "value", kicad.AtomValue(c.ChildAt(2))
			case "user":
				kind, text = "user", kicad.AtomValue(c.ChildAt(2))
			default:
				continue
			}
		default:
			continue
		}
		if h := c.Child("hide"); !h.IsNil() && (h.NumChildren() < 2 || kicad.AtomValue(h.ChildAt(1)) != "no") {
			continue
		}
		if item, ok := textItem(c, kind); ok {
			item.Text = text
			out = append(out, item)
		}
	}
	return out
}

// textItem reads the (at ...)/(layer ...)/(effects (font (size w h)
// (thickness t))) shape shared by property/fp_text/gr_text nodes (verified
// identical across all three in both corpus files, across both KiCad 7 and
// 9's differing outer node names). text is left for the caller to set --
// gr_text carries it as the node's own 2nd child; property/fp_text as the
// 3rd (see footprintTexts).
func textItem(n kicad.Node, kind string) (TextItem, bool) {
	x, y, angle := readAt(n)
	item := TextItem{Kind: kind, At: [3]float64{x, y, angle}}

	if l := n.Child("layer"); !l.IsNil() && l.NumChildren() >= 2 {
		item.Layer = kicad.AtomValue(l.ChildAt(1))
	}
	effects := n.Child("effects")
	if effects.IsNil() {
		return item, true
	}
	if font := effects.Child("font"); !font.IsNil() {
		if size := font.Child("size"); !size.IsNil() && size.NumChildren() >= 2 {
			item.Height = parseFloat(size.ChildAt(1))
		}
		if t := font.Child("thickness"); !t.IsNil() && t.NumChildren() >= 2 {
			item.Thickness = parseFloat(t.ChildAt(1))
		}
	}
	if j := effects.Child("justify"); !j.IsNil() {
		for a := range j.ChildrenFrom(1) {
			if kicad.AtomValue(a) == "mirror" {
				item.Mirror = true
			}
		}
	}
	if n.Head() == "gr_text" && n.NumChildren() >= 2 {
		item.Text = kicad.AtomValue(n.ChildAt(1))
	}
	return item, true
}

// FootprintRefValue reads a footprint's reference designator and value.
// Verified against real corpus files (SOURCES.md): KiCad 9.0 stores these
// as (property "Reference" "R6" ...) / (property "Value" ...); KiCad 7 has
// no (property ...) node for these and uses (fp_text reference "R52" ...)
// / (fp_text value ...) instead. Both are checked.
//
// Exported (not just this package's own projectFootprint internal use) so
// Phase 3 slice 5's update-PCB-from-schematic sync (cmd/server/syncpcb.go)
// can match a netlist component's own Ref against an already-placed board
// footprint without a second implementation of this same read.
func FootprintRefValue(fp kicad.Node) (ref, value string) {
	for c := range fp.Children() {
		if c.Kind() != kicad.KindList || c.NumChildren() < 3 {
			continue
		}
		switch c.Head() {
		case "property":
			switch kicad.AtomValue(c.ChildAt(1)) {
			case "Reference":
				ref = kicad.AtomValue(c.ChildAt(2))
			case "Value":
				value = kicad.AtomValue(c.ChildAt(2))
			}
		case "fp_text":
			switch kicad.AtomValue(c.ChildAt(1)) {
			case "reference":
				ref = kicad.AtomValue(c.ChildAt(2))
			case "value":
				value = kicad.AtomValue(c.ChildAt(2))
			}
		}
	}
	return ref, value
}
