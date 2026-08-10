package view

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Project builds the metadata half of BOARD_LOAD_META from a parsed
// document: source info, layers, nets, footprint metadata, and warnings.
//
// Scoped deliverable, not full §6.2/§6.3 fidelity: this does not yet
// populate BBox/PadRange/SilkRange/PadNumbers/Texts on FootprintMeta, and
// does not build any of the binary geometry buffers except the traces and
// vias buffers in buffers.go. Board outline graphics, arcs, pads, silk, and
// zone fills are not extracted. See the "Definition of done" gap this
// leaves, tracked for follow-up.
func Project(doc *kicad.Document) BoardLoadMeta {
	root := doc.Root

	meta := BoardLoadMeta{
		Type:            "BOARD_LOAD_META",
		ProtocolVersion: 2,
		Source:          projectSource(root),
		Layers:          projectLayers(root),
		Nets:            projectNets(root),
	}

	refCounts := map[string]int{}
	for _, c := range root.Children {
		if c.Kind != kicad.KindList || c.Head() != "footprint" {
			continue
		}
		fm := projectFootprint(c)
		meta.Footprints = append(meta.Footprints, fm)
		if fm.Ref != "" {
			refCounts[fm.Ref]++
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

	return meta
}

func projectSource(root *kicad.Node) Source {
	src := Source{Units: "mm", YAxis: "down"}
	if v := root.Child("version"); v != nil && len(v.Children) >= 2 {
		src.KicadVersion = v.Children[1].Raw
	}
	if g := root.Child("generator"); g != nil && len(g.Children) >= 2 {
		src.Generator = kicad.AtomValue(g.Children[1])
	}
	return src
}

func projectLayers(root *kicad.Node) []Layer {
	layersNode := root.Child("layers")
	if layersNode == nil {
		return nil
	}
	var out []Layer
	for _, c := range layersNode.Children {
		if c.Kind != kicad.KindList || len(c.Children) < 3 {
			continue
		}
		id, err := strconv.Atoi(c.Children[0].Raw)
		if err != nil {
			continue
		}
		out = append(out, Layer{
			ID:   id,
			Name: kicad.AtomValue(c.Children[1]),
			Type: c.Children[2].Raw,
		})
	}
	return out
}

func projectNets(root *kicad.Node) map[string]string {
	nets := make(map[string]string)
	for _, c := range root.Children {
		if c.Kind != kicad.KindList || c.Head() != "net" || len(c.Children) < 3 {
			continue
		}
		id := c.Children[1].Raw
		nets[id] = kicad.AtomValue(c.Children[2])
	}
	return nets
}

func projectFootprint(fp *kicad.Node) FootprintMeta {
	fm := FootprintMeta{UUID: kicad.FootprintUUID(fp)}

	if l := fp.Child("layer"); l != nil && len(l.Children) >= 2 {
		fm.Layer = kicad.AtomValue(l.Children[1])
		fm.Flipped = strings.HasPrefix(fm.Layer, "B.")
	}

	fm.Ref, fm.Value = footprintRefValue(fp)

	if x, y, angle, err := kicad.AtPosition(fp); err == nil {
		fm.Pos = [3]float64{x, y, angle}
	}

	return fm
}

// footprintRefValue reads a footprint's reference designator and value.
// Verified against real corpus files (SOURCES.md): KiCad 9.0 stores these
// as (property "Reference" "R6" ...) / (property "Value" ...); KiCad 7 has
// no (property ...) node for these and uses (fp_text reference "R52" ...)
// / (fp_text value ...) instead. Both are checked.
func footprintRefValue(fp *kicad.Node) (ref, value string) {
	for _, c := range fp.Children {
		if c.Kind != kicad.KindList || len(c.Children) < 3 {
			continue
		}
		switch c.Head() {
		case "property":
			switch kicad.AtomValue(c.Children[1]) {
			case "Reference":
				ref = kicad.AtomValue(c.Children[2])
			case "Value":
				value = kicad.AtomValue(c.Children[2])
			}
		case "fp_text":
			switch kicad.AtomValue(c.Children[1]) {
			case "reference":
				ref = kicad.AtomValue(c.Children[2])
			case "value":
				value = kicad.AtomValue(c.Children[2])
			}
		}
	}
	return ref, value
}
