package kicad

import (
	"fmt"
	"strconv"
	"strings"
)

func parseFloatArg(list Node, argIndex int, context string) (float64, error) {
	if list.IsNil() || list.NumChildren() <= argIndex {
		return 0, fmt.Errorf("kicad: %s missing argument %d", context, argIndex)
	}
	v, err := strconv.ParseFloat(list.ChildAt(argIndex).Raw(), 64)
	if err != nil {
		return 0, fmt.Errorf("kicad: %s: parsing argument %d: %w", context, argIndex, err)
	}
	return v, nil
}

// SegmentFields reads a (segment (start X Y) (end X Y) (width W) (layer L)
// (net N) (uuid|tstamp ID)) node's current field values -- the read-side
// counterpart to NewSegment, used to report a re-inserted segment's state
// the same way its original CREATE_TRACE request would have (architecture
// Δ1: undo-of-delete/redo-of-create must report as if freshly created).
func SegmentFields(seg Node) (startX, startY, endX, endY, width float64, layer string, net int, err error) {
	start := seg.Child("start")
	end := seg.Child("end")
	widthNode := seg.Child("width")
	layerNode := seg.Child("layer")
	netNode := seg.Child("net")
	if start.IsNil() || end.IsNil() || widthNode.IsNil() || layerNode.IsNil() || netNode.IsNil() {
		return 0, 0, 0, 0, 0, "", 0, fmt.Errorf("kicad: segment missing a required field")
	}
	if startX, err = parseFloatArg(start, 1, "segment.start"); err != nil {
		return
	}
	if startY, err = parseFloatArg(start, 2, "segment.start"); err != nil {
		return
	}
	if endX, err = parseFloatArg(end, 1, "segment.end"); err != nil {
		return
	}
	if endY, err = parseFloatArg(end, 2, "segment.end"); err != nil {
		return
	}
	if width, err = parseFloatArg(widthNode, 1, "segment.width"); err != nil {
		return
	}
	layer = atomValue(layerNode.ChildAt(1))
	netVal, convErr := strconv.Atoi(atomValue(netNode.ChildAt(1)))
	if convErr != nil {
		return 0, 0, 0, 0, 0, "", 0, fmt.Errorf("kicad: segment.net: %w", convErr)
	}
	net = netVal
	return startX, startY, endX, endY, width, layer, net, nil
}

// ViaFields reads a (via (at X Y) (size S) (drill D) (layers "L1" "L2")
// (net N) (uuid|tstamp ID)) node's current field values, the read-side
// counterpart to NewVia.
func ViaFields(via Node) (x, y, size, drill float64, layer1, layer2 string, net int, err error) {
	at := via.Child("at")
	sizeNode := via.Child("size")
	drillNode := via.Child("drill")
	layersNode := via.Child("layers")
	netNode := via.Child("net")
	if at.IsNil() || sizeNode.IsNil() || drillNode.IsNil() || layersNode.IsNil() || netNode.IsNil() || layersNode.NumChildren() < 3 {
		return 0, 0, 0, 0, "", "", 0, fmt.Errorf("kicad: via missing a required field")
	}
	if x, err = parseFloatArg(at, 1, "via.at"); err != nil {
		return
	}
	if y, err = parseFloatArg(at, 2, "via.at"); err != nil {
		return
	}
	if size, err = parseFloatArg(sizeNode, 1, "via.size"); err != nil {
		return
	}
	if drill, err = parseFloatArg(drillNode, 1, "via.drill"); err != nil {
		return
	}
	layer1 = atomValue(layersNode.ChildAt(1))
	layer2 = atomValue(layersNode.ChildAt(2))
	netVal, convErr := strconv.Atoi(atomValue(netNode.ChildAt(1)))
	if convErr != nil {
		return 0, 0, 0, 0, "", "", 0, fmt.Errorf("kicad: via.net: %w", convErr)
	}
	net = netVal
	return x, y, size, drill, layer1, layer2, net, nil
}

// GraphicFields reads a (gr_line (start X Y) (end X Y) (stroke (width W)
// ...) (layer L) (uuid|tstamp ID)) node's current field values, the
// read-side counterpart to NewGraphic.
func GraphicFields(gr Node) (startX, startY, endX, endY, width float64, layer string, err error) {
	start := gr.Child("start")
	end := gr.Child("end")
	stroke := gr.Child("stroke")
	layerNode := gr.Child("layer")
	if start.IsNil() || end.IsNil() || stroke.IsNil() || layerNode.IsNil() {
		return 0, 0, 0, 0, 0, "", fmt.Errorf("kicad: gr_line missing a required field")
	}
	widthNode := stroke.Child("width")
	if widthNode.IsNil() {
		return 0, 0, 0, 0, 0, "", fmt.Errorf("kicad: gr_line.stroke missing width")
	}
	if startX, err = parseFloatArg(start, 1, "gr_line.start"); err != nil {
		return
	}
	if startY, err = parseFloatArg(start, 2, "gr_line.start"); err != nil {
		return
	}
	if endX, err = parseFloatArg(end, 1, "gr_line.end"); err != nil {
		return
	}
	if endY, err = parseFloatArg(end, 2, "gr_line.end"); err != nil {
		return
	}
	if width, err = parseFloatArg(widthNode, 1, "gr_line.stroke.width"); err != nil {
		return
	}
	layer = atomValue(layerNode.ChildAt(1))
	return startX, startY, endX, endY, width, layer, nil
}

// TextFields reads a (gr_text "TEXT" (at X Y [ANGLE]) (layer L)
// (uuid|tstamp ID) (effects (font (size H H) (thickness T)))) node's
// current field values, the read-side counterpart to NewText. text is
// returned decoded (backslash-escapes resolved), the inverse of
// QuoteString.
func TextFields(gr Node) (text string, x, y, angle float64, layer string, height, thickness float64, err error) {
	if gr.NumChildren() < 2 {
		return "", 0, 0, 0, "", 0, 0, fmt.Errorf("kicad: gr_text missing its text argument")
	}
	text = unquoteKiCadString(gr.ChildAt(1).Raw())

	at := gr.Child("at")
	layerNode := gr.Child("layer")
	effects := gr.Child("effects")
	if at.IsNil() || layerNode.IsNil() || effects.IsNil() {
		return "", 0, 0, 0, "", 0, 0, fmt.Errorf("kicad: gr_text missing a required field")
	}
	font := effects.Child("font")
	if font.IsNil() {
		return "", 0, 0, 0, "", 0, 0, fmt.Errorf("kicad: gr_text.effects missing font")
	}
	sizeNode := font.Child("size")
	thicknessNode := font.Child("thickness")
	if sizeNode.IsNil() || thicknessNode.IsNil() {
		return "", 0, 0, 0, "", 0, 0, fmt.Errorf("kicad: gr_text.effects.font missing size/thickness")
	}
	if x, err = parseFloatArg(at, 1, "gr_text.at"); err != nil {
		return
	}
	if y, err = parseFloatArg(at, 2, "gr_text.at"); err != nil {
		return
	}
	if at.NumChildren() >= 4 {
		if angle, err = parseFloatArg(at, 3, "gr_text.at"); err != nil {
			return
		}
	}
	if height, err = parseFloatArg(sizeNode, 1, "gr_text.effects.font.size"); err != nil {
		return
	}
	if thickness, err = parseFloatArg(thicknessNode, 1, "gr_text.effects.font.thickness"); err != nil {
		return
	}
	layer = atomValue(layerNode.ChildAt(1))
	return text, x, y, angle, layer, height, thickness, nil
}

// unquoteKiCadString decodes a raw quoted-atom string literal, the inverse
// of QuoteString: strips the surrounding quotes and resolves \\, \", and
// \n back to their literal characters.
func unquoteKiCadString(raw string) string {
	s := raw
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
