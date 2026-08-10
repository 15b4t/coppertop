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
