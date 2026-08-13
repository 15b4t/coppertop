package kicad

import (
	"fmt"
	"strconv"
)

func parseFloatArg(list *Node, argIndex int, context string) (float64, error) {
	if list == nil || len(list.Children) <= argIndex {
		return 0, fmt.Errorf("kicad: %s missing argument %d", context, argIndex)
	}
	v, err := strconv.ParseFloat(list.Children[argIndex].Raw, 64)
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
func SegmentFields(seg *Node) (startX, startY, endX, endY, width float64, layer string, net int, err error) {
	start := seg.Child("start")
	end := seg.Child("end")
	widthNode := seg.Child("width")
	layerNode := seg.Child("layer")
	netNode := seg.Child("net")
	if start == nil || end == nil || widthNode == nil || layerNode == nil || netNode == nil {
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
	layer = atomValue(layerNode.Children[1])
	netVal, convErr := strconv.Atoi(atomValue(netNode.Children[1]))
	if convErr != nil {
		return 0, 0, 0, 0, 0, "", 0, fmt.Errorf("kicad: segment.net: %w", convErr)
	}
	net = netVal
	return startX, startY, endX, endY, width, layer, net, nil
}

// ViaFields reads a (via (at X Y) (size S) (drill D) (layers "L1" "L2")
// (net N) (uuid|tstamp ID)) node's current field values, the read-side
// counterpart to NewVia.
func ViaFields(via *Node) (x, y, size, drill float64, layer1, layer2 string, net int, err error) {
	at := via.Child("at")
	sizeNode := via.Child("size")
	drillNode := via.Child("drill")
	layersNode := via.Child("layers")
	netNode := via.Child("net")
	if at == nil || sizeNode == nil || drillNode == nil || layersNode == nil || netNode == nil || len(layersNode.Children) < 3 {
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
	layer1 = atomValue(layersNode.Children[1])
	layer2 = atomValue(layersNode.Children[2])
	netVal, convErr := strconv.Atoi(atomValue(netNode.Children[1]))
	if convErr != nil {
		return 0, 0, 0, 0, "", "", 0, fmt.Errorf("kicad: via.net: %w", convErr)
	}
	net = netVal
	return x, y, size, drill, layer1, layer2, net, nil
}
