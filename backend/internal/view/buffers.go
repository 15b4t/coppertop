package view

import (
	"encoding/binary"
	"math"
	"strconv"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// EncodeBuffer writes one binary geometry frame: a 12-byte header
// (buffer_id, element_count, stride, all little-endian uint32) followed by
// the flattened float32 values. stride is floats per record.
func EncodeBuffer(bufferID, stride uint32, values []float32) []byte {
	count := uint32(0)
	if stride > 0 {
		count = uint32(len(values)) / stride
	}
	buf := make([]byte, 12+len(values)*4)
	binary.LittleEndian.PutUint32(buf[0:4], bufferID)
	binary.LittleEndian.PutUint32(buf[4:8], count)
	binary.LittleEndian.PutUint32(buf[8:12], stride)
	for i, v := range values {
		binary.LittleEndian.PutUint32(buf[12+i*4:16+i*4], math.Float32bits(v))
	}
	return buf
}

// topLevelIdentities resolves every top-level node whose Head() is head to
// its wire identity -- a real (uuid ...)/(tstamp ...) value where present
// and unique, a derived-path fallback otherwise -- the same rule
// Project already applies to footprints (kicad.ResolveTopLevelIdentities's
// own doc comment). Reused here so pre-existing segments/vias become
// addressable client-side (hit-testable, selectable, snap-targetable) the
// same way footprints already are, instead of only objects created this
// session (which get a real server-assigned identity from the object
// lifecycle protocol, session.CreateSegment/CreateVia).
func topLevelIdentities(root kicad.Node, head string) map[kicad.Node]string {
	_, byNode := kicad.ResolveTopLevelIdentities(root, func(n kicad.Node) bool {
		return n.Kind() == kicad.KindList && n.Head() == head
	})
	return byNode
}

// segmentLayerMask maps a (segment ...) node's single (layer ...) value to
// the same layer_mask bit convention padLayerMask/viaLayerMask already use
// (F.Cu=1, B.Cu=2, inner=4) -- verified against real corpus segments
// (backend/testdata/boards/large.kicad_pcb, a real 12-copper-layer board):
// both F.Cu/B.Cu and In1.Cu..In9.Cu segments are present. A segment has
// exactly one layer (not a list like a pad's/via's (layers ...)), so there
// is no all-copper case here.
func segmentLayerMask(c kicad.Node) int {
	layer := c.Child("layer")
	if layer.IsNil() || layer.NumChildren() < 2 {
		return 0
	}
	switch kicad.AtomValue(layer.ChildAt(1)) {
	case "F.Cu":
		return 1
	case "B.Cu":
		return 2
	default:
		return 4
	}
}

// Traces extracts top-level (segment ...) nodes into the "traces" buffer
// layout: [x1,y1,x2,y2,width,net_id,layer_mask] per record, plus a
// parallel, index-aligned identity slice (see topLevelIdentities). nt
// resolves each segment's (net ...) field to a stable id regardless of
// whether the document uses KiCad's pre-v10 numeric convention or v10's
// name-only one (see kicad.NetTable).
func Traces(root kicad.Node, nt *kicad.NetTable) (values []float32, uuids []string) {
	return TracesIdentified(root, nt, nil)
}

// TracesIdentified is Traces with the wire identities supplied by the
// caller (a live session's own id map, so derived-path ids stay stable
// across deletes -- see session.Session.NodeIdentities). A nil ids derives
// them from root's current shape, which is only safe for a document that
// has never had a child removed (a freshly parsed one).
func TracesIdentified(root kicad.Node, nt *kicad.NetTable, ids map[kicad.Node]string) (values []float32, uuids []string) {
	if ids == nil {
		ids = topLevelIdentities(root, "segment")
	}
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "segment" {
			continue
		}
		start, end, width := c.Child("start"), c.Child("end"), c.Child("width")
		if start.IsNil() || end.IsNil() || width.IsNil() ||
			start.NumChildren() < 3 || end.NumChildren() < 3 || width.NumChildren() < 2 {
			continue
		}
		values = append(values,
			float32(parseFloat(start.ChildAt(1))), float32(parseFloat(start.ChildAt(2))),
			float32(parseFloat(end.ChildAt(1))), float32(parseFloat(end.ChildAt(2))),
			float32(parseFloat(width.ChildAt(1))),
			float32(nt.Code(c.Child("net"))),
			float32(segmentLayerMask(c)),
		)
		uuids = append(uuids, ids[c])
	}
	return values, uuids
}

// viaLayerMask maps a (via ...) node's (layers L1 L2) pair to the same
// layer_mask convention as padLayerMask/segmentLayerMask. Verified against
// real corpus vias (large.kicad_pcb): a through via lists ("F.Cu" "B.Cu")
// (sometimes with every inner layer named in between, for older-KiCad-
// version compatibility -- still front-to-back, still a through via), a
// buried via lists only inner layers (e.g. "In1.Cu" "In2.Cu"). A
// front-only or back-only blind via (neither present in either corpus
// board) falls back to that single bit -- unverified against a real
// example, flagged rather than silently assumed correct.
func viaLayerMask(c kicad.Node) int {
	const (
		layerFCu   = 1
		layerBCu   = 2
		layerInner = 4
		layerAllCu = 8 // through via: spans front to back
	)
	layers := c.Child("layers")
	if layers.IsNil() {
		return 0
	}
	hasF, hasB := false, false
	for lc := range layers.ChildrenFrom(1) {
		switch kicad.AtomValue(lc) {
		case "F.Cu":
			hasF = true
		case "B.Cu":
			hasB = true
		}
	}
	switch {
	case hasF && hasB:
		return layerAllCu
	case hasF:
		return layerFCu
	case hasB:
		return layerBCu
	default:
		return layerInner // buried via: only inner layers named
	}
}

// Vias extracts top-level (via ...) nodes into the "vias" buffer layout:
// [x,y,diameter,drill,net_id,layer_mask] per record, plus a parallel,
// index-aligned identity slice (see topLevelIdentities and Traces).
func Vias(root kicad.Node, nt *kicad.NetTable) (values []float32, uuids []string) {
	return ViasIdentified(root, nt, nil)
}

// ViasIdentified is Vias with caller-supplied wire identities; see
// TracesIdentified.
func ViasIdentified(root kicad.Node, nt *kicad.NetTable, ids map[kicad.Node]string) (values []float32, uuids []string) {
	if ids == nil {
		ids = topLevelIdentities(root, "via")
	}
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "via" {
			continue
		}
		at, size, drill := c.Child("at"), c.Child("size"), c.Child("drill")
		if at.IsNil() || size.IsNil() || drill.IsNil() ||
			at.NumChildren() < 3 || size.NumChildren() < 2 || drill.NumChildren() < 2 {
			continue
		}
		values = append(values,
			float32(parseFloat(at.ChildAt(1))), float32(parseFloat(at.ChildAt(2))),
			float32(parseFloat(size.ChildAt(1))),
			float32(parseFloat(drill.ChildAt(1))),
			float32(nt.Code(c.Child("net"))),
			float32(viaLayerMask(c)),
		)
		uuids = append(uuids, ids[c])
	}
	return values, uuids
}

// Arcs extracts top-level (arc ...) nodes -- copper trace arcs, distinct
// from the straight (segment ...) nodes Traces handles -- into the "arcs"
// buffer layout: [x1,y1,mx,my,x2,y2,width,net_id] per record, start/
// mid/end exactly as KiCad stores them (no flattening: the client owns
// that).
//
// Neither corpus board (backend/testdata/boards) contains a top-level
// (arc ...) node -- both are trace-arc-free layouts -- so this function's
// field names are verified only indirectly, via the identically-shaped
// (start)/(mid)/(end) triple on the (fp_arc ...) and (gr_arc ...) nodes
// that both corpus files do contain (see Graphics). Flag if a real
// copper-arc board surfaces and this needs re-verification.
func Arcs(root kicad.Node, nt *kicad.NetTable) []float32 {
	var out []float32
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "arc" {
			continue
		}
		start, mid, end, width := c.Child("start"), c.Child("mid"), c.Child("end"), c.Child("width")
		if start.IsNil() || mid.IsNil() || end.IsNil() || width.IsNil() ||
			start.NumChildren() < 3 || mid.NumChildren() < 3 || end.NumChildren() < 3 || width.NumChildren() < 2 {
			continue
		}
		out = append(out,
			float32(parseFloat(start.ChildAt(1))), float32(parseFloat(start.ChildAt(2))),
			float32(parseFloat(mid.ChildAt(1))), float32(parseFloat(mid.ChildAt(2))),
			float32(parseFloat(end.ChildAt(1))), float32(parseFloat(end.ChildAt(2))),
			float32(parseFloat(width.ChildAt(1))),
			float32(nt.Code(c.Child("net"))),
		)
	}
	return out
}

// Graphics extracts the board outline -- top-level (gr_line ...) and
// (gr_arc ...) nodes on the "Edge.Cuts" layer -- into the "graphics" buffer
// layout: [x1,y1,x2,y2,width,kind] per record, kind 1 = segment,
// 2 = arc-flattened chord.
//
// Scoped to Edge.Cuts only: other graphic layers (Dwgs.User, Cmts.User,
// F.Fab, ...) are reference/fab markup, not needed to render or edit
// placement, and are out of the BOARD_LOAD_META payload's stated scope.
//
// Deviation from the original Phase 1 spec's prose
// (docs/architecture/archive/phase_01.md §6.3, historical/frozen --
// CLAUDE.md), recorded rather than silently resolved: the spec's
// "graphics" stride (6 floats: two endpoints + width + kind) has no room
// for the curvature (a third point) a client would need to flatten an arc
// itself, even though the surrounding text says arcs are "flattened
// client-side". The "graphics" row of the stride table taken literally --
// "kind: 2 = arc-flattened chord" -- describes a record that IS already a
// flattened chord, which only a stride carrying start+end can hold. This
// function follows the stride table: gr_arc is flattened here, server-side,
// to a run of stride-6 kind=2 chord records at up to maxChordErrorMM (the
// archived spec's own stated tolerance); gr_line is a single stride-6
// kind=1 record. The "arcs" buffer (Arcs, above) is reserved for copper
// trace arcs, which the client genuinely does need full curvature for
// (re-baking after a drag, live re-triangulation) -- Edge.Cuts never
// moves, so pre-flattening it costs nothing. None of the current topical
// architecture docs document this buffer-encoding-level deviation either;
// still tracked as a doc-only follow-up.
//
// Verified against real corpus content: both small.kicad_pcb and
// medium.kicad_pcb have exactly 6 gr_line and 6 gr_arc nodes on Edge.Cuts.
// gr_circle exists elsewhere in both files (footprint silk only) and
// gr_rect/gr_poly don't appear anywhere in either file; neither has a real
// Edge.Cuts example to verify field names against, so both are left
// unhandled (skipped, not guessed) rather than implemented from an assumed
// shape.
func Graphics(root kicad.Node) []float32 {
	var out []float32
	for c := range root.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "gr_line":
			if !isEdgeCuts(c) {
				continue
			}
			start, end := c.Child("start"), c.Child("end")
			width := strokeWidth(c)
			if start.IsNil() || end.IsNil() || start.NumChildren() < 3 || end.NumChildren() < 3 {
				continue
			}
			out = append(out,
				float32(parseFloat(start.ChildAt(1))), float32(parseFloat(start.ChildAt(2))),
				float32(parseFloat(end.ChildAt(1))), float32(parseFloat(end.ChildAt(2))),
				float32(width), 1,
			)
		case "gr_arc":
			if !isEdgeCuts(c) {
				continue
			}
			start, mid, end := c.Child("start"), c.Child("mid"), c.Child("end")
			width := strokeWidth(c)
			if start.IsNil() || mid.IsNil() || end.IsNil() ||
				start.NumChildren() < 3 || mid.NumChildren() < 3 || end.NumChildren() < 3 {
				continue
			}
			s := point{parseFloat(start.ChildAt(1)), parseFloat(start.ChildAt(2))}
			m := point{parseFloat(mid.ChildAt(1)), parseFloat(mid.ChildAt(2))}
			e := point{parseFloat(end.ChildAt(1)), parseFloat(end.ChildAt(2))}
			pts := flattenArc(s, m, e)
			for i := 0; i+1 < len(pts); i++ {
				out = append(out,
					float32(pts[i].x), float32(pts[i].y),
					float32(pts[i+1].x), float32(pts[i+1].y),
					float32(width), 2,
				)
			}
		}
	}
	return out
}

func isEdgeCuts(n kicad.Node) bool {
	l := n.Child("layer")
	return !l.IsNil() && l.NumChildren() >= 2 && kicad.AtomValue(l.ChildAt(1)) == "Edge.Cuts"
}

// strokeWidth reads a (stroke (width w) ...) child, verified against real
// gr_line/gr_arc/fp_line/fp_poly/fp_circle nodes in the corpus, all of
// which carry width this way rather than a direct (width ...) child (that
// direct form is what (segment ...) and (via ...) use instead -- see
// Traces/Vias).
func strokeWidth(n kicad.Node) float64 {
	stroke := n.Child("stroke")
	if stroke.IsNil() {
		return 0
	}
	w := stroke.Child("width")
	if w.IsNil() || w.NumChildren() < 2 {
		return 0
	}
	return parseFloat(w.ChildAt(1))
}

// ZonePolygon is one (filled_polygon ...) fill region, the natural
// per-record unit for the "zone_fill" buffer (Zone's own struct is
// per-buffer_id, i.e. per filled_polygon, not per KiCad (zone ...) object --
// a single zone with pour split around obstacles legitimately produces many
// filled_polygon children, verified in medium.kicad_pcb: 20 zones have
// exactly 1, but one has 47).
type ZonePolygon struct {
	Values   []float32 // stride 2: x,y, concatenated ring points
	Layer    string
	NetID    int
	RuleArea bool
	Unfilled bool
}

// ZoneFills extracts every (filled_polygon ...) inside every top-level
// (zone ...) node. hole_indices is always empty: verified against both
// corpus files (small.kicad_pcb's 3 zones, medium.kicad_pcb's 28 zones,
// 89 filled_polygon children total) -- neither file's filled_polygon ever
// contains more than one ring's worth of (pts ...); a pour excluding a pad
// clearance is represented by the outer boundary routing around the
// exclusion, not by a nested hole ring. This resolves OQ-4 for the two
// KiCad major versions in the corpus (7 and 9): there is no
// hole-ring-inside-one-polygon representation to split on, so
// view.Zone.HoleIndices is left unset by the caller building it from this.
// A (filled_polygon ...) tagged (island) -- an electrically isolated
// fill region -- is still real fill geometry and is included; "island" is
// not a synonym for "unfilled".
func ZoneFills(root kicad.Node, nt *kicad.NetTable) []ZonePolygon {
	var out []ZonePolygon
	for zone := range root.Children() {
		if zone.Kind() != kicad.KindList || zone.Head() != "zone" {
			continue
		}
		ruleArea := !zone.Child("keepout").IsNil()
		net := nt.Code(zone.Child("net"))
		filled := false
		for fp := range zone.Children() {
			if fp.Kind() != kicad.KindList || fp.Head() != "filled_polygon" {
				continue
			}
			filled = true
			layer := ""
			if l := fp.Child("layer"); !l.IsNil() && l.NumChildren() >= 2 {
				layer = kicad.AtomValue(l.ChildAt(1))
			}
			out = append(out, ZonePolygon{
				Values:   ptsValues(fp.Child("pts")),
				Layer:    layer,
				NetID:    net,
				RuleArea: ruleArea,
			})
		}
		if !filled && !ruleArea {
			out = append(out, ZonePolygon{NetID: net, RuleArea: ruleArea, Unfilled: true})
		}
	}
	return out
}

// ptsValues flattens a (pts (xy x y) (xy x y) ...) node into a stride-2
// [x,y,x,y,...] slice.
func ptsValues(pts kicad.Node) []float32 {
	if pts.IsNil() {
		return nil
	}
	var out []float32
	for c := range pts.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "xy" || c.NumChildren() < 3 {
			continue
		}
		out = append(out, float32(parseFloat(c.ChildAt(1))), float32(parseFloat(c.ChildAt(2))))
	}
	return out
}

func parseFloat(n kicad.Node) float64 {
	v, _ := strconv.ParseFloat(n.Raw(), 64)
	return v
}
