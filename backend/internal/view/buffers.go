package view

import (
	"encoding/binary"
	"math"
	"strconv"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// EncodeBuffer writes one binary geometry frame: a 12-byte header
// (buffer_id, element_count, stride, all little-endian uint32) followed by
// the flattened float32 values (§6.1). stride is floats per record.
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

// Traces extracts top-level (segment ...) nodes into the "traces" buffer
// layout (§6.3): [x1,y1,x2,y2,width,net_id] per record.
func Traces(root *kicad.Node) []float32 {
	var out []float32
	for _, c := range root.Children {
		if c.Kind != kicad.KindList || c.Head() != "segment" {
			continue
		}
		start, end, width := c.Child("start"), c.Child("end"), c.Child("width")
		if start == nil || end == nil || width == nil ||
			len(start.Children) < 3 || len(end.Children) < 3 || len(width.Children) < 2 {
			continue
		}
		out = append(out,
			float32(parseFloat(start.Children[1])), float32(parseFloat(start.Children[2])),
			float32(parseFloat(end.Children[1])), float32(parseFloat(end.Children[2])),
			float32(parseFloat(width.Children[1])),
			float32(netID(c)),
		)
	}
	return out
}

// Vias extracts top-level (via ...) nodes into the "vias" buffer layout
// (§6.3): [x,y,diameter,drill,net_id,layer_mask] per record.
//
// Simplification: layer_mask is always the all-copper bit (8). Phase 1's
// non-goals (§9) cap inner-layer fidelity at "one aggregate In.Cu toggle",
// so distinguishing a through via from a blind/buried one isn't needed yet
// -- but this means every via renders as if it spans all copper layers.
func Vias(root *kicad.Node) []float32 {
	const allCopperMask = 8
	var out []float32
	for _, c := range root.Children {
		if c.Kind != kicad.KindList || c.Head() != "via" {
			continue
		}
		at, size, drill := c.Child("at"), c.Child("size"), c.Child("drill")
		if at == nil || size == nil || drill == nil ||
			len(at.Children) < 3 || len(size.Children) < 2 || len(drill.Children) < 2 {
			continue
		}
		out = append(out,
			float32(parseFloat(at.Children[1])), float32(parseFloat(at.Children[2])),
			float32(parseFloat(size.Children[1])),
			float32(parseFloat(drill.Children[1])),
			float32(netID(c)),
			allCopperMask,
		)
	}
	return out
}

// Arcs extracts top-level (arc ...) nodes -- copper trace arcs, distinct
// from the straight (segment ...) nodes Traces handles -- into the "arcs"
// buffer layout (§6.3): [x1,y1,mx,my,x2,y2,width,net_id] per record, start/
// mid/end exactly as KiCad stores them (no flattening: the client owns
// that, per §6.3).
//
// Neither corpus board (backend/testdata/boards) contains a top-level
// (arc ...) node -- both are trace-arc-free layouts -- so this function's
// field names are verified only indirectly, via the identically-shaped
// (start)/(mid)/(end) triple on the (fp_arc ...) and (gr_arc ...) nodes
// that both corpus files do contain (see Graphics). Flag if a real
// copper-arc board surfaces and this needs re-verification.
func Arcs(root *kicad.Node) []float32 {
	var out []float32
	for _, c := range root.Children {
		if c.Kind != kicad.KindList || c.Head() != "arc" {
			continue
		}
		start, mid, end, width := c.Child("start"), c.Child("mid"), c.Child("end"), c.Child("width")
		if start == nil || mid == nil || end == nil || width == nil ||
			len(start.Children) < 3 || len(mid.Children) < 3 || len(end.Children) < 3 || len(width.Children) < 2 {
			continue
		}
		out = append(out,
			float32(parseFloat(start.Children[1])), float32(parseFloat(start.Children[2])),
			float32(parseFloat(mid.Children[1])), float32(parseFloat(mid.Children[2])),
			float32(parseFloat(end.Children[1])), float32(parseFloat(end.Children[2])),
			float32(parseFloat(width.Children[1])),
			float32(netID(c)),
		)
	}
	return out
}

// Graphics extracts the board outline -- top-level (gr_line ...) and
// (gr_arc ...) nodes on the "Edge.Cuts" layer -- into the "graphics" buffer
// layout (§6.3): [x1,y1,x2,y2,width,kind] per record, kind 1 = segment,
// 2 = arc-flattened chord.
//
// Scoped to Edge.Cuts only: other graphic layers (Dwgs.User, Cmts.User,
// F.Fab, ...) are reference/fab markup, not needed to render or edit
// placement, and are out of the §6.2 payload's stated scope.
//
// Deviation from §6.3's prose, recorded rather than silently resolved: the
// spec's "graphics" stride (6 floats: two endpoints + width + kind) has no
// room for the curvature (a third point) a client would need to flatten an
// arc itself, even though the surrounding text says arcs are "flattened
// client-side". The "graphics" row of the stride table taken literally --
// "kind: 2 = arc-flattened chord" -- describes a record that IS already a
// flattened chord, which only a stride carrying start+end can hold. This
// function follows the stride table: gr_arc is flattened here, server-side,
// to a run of stride-6 kind=2 chord records at up to maxChordErrorMM
// (§6.3's own stated tolerance); gr_line is a single stride-6 kind=1
// record. The "arcs" buffer (Arcs, above) is reserved for copper trace
// arcs, which the client genuinely does need full curvature for (re-baking
// after a drag, live re-triangulation) -- Edge.Cuts never moves, so
// pre-flattening it costs nothing. docs/architecture_phase_01.md should be
// updated to state this explicitly; tracked as a doc-only follow-up.
//
// Verified against real corpus content: both small.kicad_pcb and
// medium.kicad_pcb have exactly 6 gr_line and 6 gr_arc nodes on Edge.Cuts.
// gr_circle exists elsewhere in both files (footprint silk only) and
// gr_rect/gr_poly don't appear anywhere in either file; neither has a real
// Edge.Cuts example to verify field names against, so both are left
// unhandled (skipped, not guessed) rather than implemented from an assumed
// shape.
func Graphics(root *kicad.Node) []float32 {
	var out []float32
	for _, c := range root.Children {
		if c.Kind != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "gr_line":
			if !isEdgeCuts(c) {
				continue
			}
			start, end := c.Child("start"), c.Child("end")
			width := strokeWidth(c)
			if start == nil || end == nil || len(start.Children) < 3 || len(end.Children) < 3 {
				continue
			}
			out = append(out,
				float32(parseFloat(start.Children[1])), float32(parseFloat(start.Children[2])),
				float32(parseFloat(end.Children[1])), float32(parseFloat(end.Children[2])),
				float32(width), 1,
			)
		case "gr_arc":
			if !isEdgeCuts(c) {
				continue
			}
			start, mid, end := c.Child("start"), c.Child("mid"), c.Child("end")
			width := strokeWidth(c)
			if start == nil || mid == nil || end == nil ||
				len(start.Children) < 3 || len(mid.Children) < 3 || len(end.Children) < 3 {
				continue
			}
			s := point{parseFloat(start.Children[1]), parseFloat(start.Children[2])}
			m := point{parseFloat(mid.Children[1]), parseFloat(mid.Children[2])}
			e := point{parseFloat(end.Children[1]), parseFloat(end.Children[2])}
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

func isEdgeCuts(n *kicad.Node) bool {
	l := n.Child("layer")
	return l != nil && len(l.Children) >= 2 && kicad.AtomValue(l.Children[1]) == "Edge.Cuts"
}

// strokeWidth reads a (stroke (width w) ...) child, verified against real
// gr_line/gr_arc/fp_line/fp_poly/fp_circle nodes in the corpus, all of
// which carry width this way rather than a direct (width ...) child (that
// direct form is what (segment ...) and (via ...) use instead -- see
// Traces/Vias).
func strokeWidth(n *kicad.Node) float64 {
	stroke := n.Child("stroke")
	if stroke == nil {
		return 0
	}
	w := stroke.Child("width")
	if w == nil || len(w.Children) < 2 {
		return 0
	}
	return parseFloat(w.Children[1])
}

// ZonePolygon is one (filled_polygon ...) fill region, the natural
// per-record unit for the "zone_fill" buffer (§6.2's Zone struct is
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
func ZoneFills(root *kicad.Node) []ZonePolygon {
	var out []ZonePolygon
	for _, zone := range root.Children {
		if zone.Kind != kicad.KindList || zone.Head() != "zone" {
			continue
		}
		ruleArea := zone.Child("keepout") != nil
		net := 0
		if n := zone.Child("net"); n != nil && len(n.Children) >= 2 {
			net = int(parseFloat(n.Children[1]))
		}
		filled := false
		for _, fp := range zone.Children {
			if fp.Kind != kicad.KindList || fp.Head() != "filled_polygon" {
				continue
			}
			filled = true
			layer := ""
			if l := fp.Child("layer"); l != nil && len(l.Children) >= 2 {
				layer = kicad.AtomValue(l.Children[1])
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
func ptsValues(pts *kicad.Node) []float32 {
	if pts == nil {
		return nil
	}
	var out []float32
	for _, c := range pts.Children {
		if c.Kind != kicad.KindList || c.Head() != "xy" || len(c.Children) < 3 {
			continue
		}
		out = append(out, float32(parseFloat(c.Children[1])), float32(parseFloat(c.Children[2])))
	}
	return out
}

func netID(parent *kicad.Node) float64 {
	net := parent.Child("net")
	if net == nil || len(net.Children) < 2 {
		return 0
	}
	return parseFloat(net.Children[1])
}

func parseFloat(n *kicad.Node) float64 {
	v, _ := strconv.ParseFloat(n.Raw, 64)
	return v
}
