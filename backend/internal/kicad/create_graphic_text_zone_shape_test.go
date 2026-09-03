package kicad

import (
	"strconv"
	"strings"
	"testing"
)

// TestNewGraphicMatchesRealCorpusShape reconstructs NewGraphic from a real
// gr_line node's own field values (start/end/width/layer/identity) --
// pulled from the parsed document, not hand-typed -- and asserts the
// output is byte-for-byte identical to that real node's own serialized
// form, in both real conventions (ISS-15's remaining scope: NewGraphic/
// NewText/NewZone version-awareness, NewVia/NewSegment already fixed in
// commit 538ea07). This is the same "diff a generated line against a real
// line pulled from the corpus" discipline TestDetectNodeShapeAcrossCorpus's
// own doc comment establishes for via/segment, extended to gr_line's own
// more complex nested (stroke ...) shape -- see NewGraphic's doc comment
// for why a "forced" leading is needed on top of the plain single-line/
// one-field-per-line split (gr_line's own stroke child always attaches on
// its own line, in BOTH conventions).
//
// Only matches against a real gr_line whose stroke type is "solid" --
// NewGraphic always writes "solid" (it doesn't take a type parameter), so
// a real "default"/"dashed"/etc. stroke type would fail on a field
// NewGraphic was never asked to reproduce, not on shape.
func TestNewGraphicMatchesRealCorpusShape(t *testing.T) {
	tests := []struct {
		file          string
		wantMultiline bool
	}{
		{"medium.kicad_pcb", false}, // pre-8.0 (KiCad 7), verified: no generator_version field, SOURCES.md
		{"small.kicad_pcb", true},   // 8.0+ (KiCad 9.0), verified: generator_version "9.0", SOURCES.md
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			doc := parseCorpusBoard(t, tt.file)
			root := doc.Root()
			shape := DetectNodeShape(root)
			if shape.Multiline != tt.wantMultiline {
				t.Fatalf("DetectNodeShape(%s).Multiline = %v, want %v", tt.file, shape.Multiline, tt.wantMultiline)
			}
			style := DetectIdentityStyle(root)

			var realNode Node
			for c := range root.Children() {
				if c.Kind() != KindList || c.Head() != "gr_line" {
					continue
				}
				stroke := c.Child("stroke")
				if stroke.IsNil() {
					continue
				}
				typeNode := stroke.Child("type")
				if !typeNode.IsNil() && typeNode.NumChildren() >= 2 && AtomValue(typeNode.ChildAt(1)) == "solid" {
					realNode = c
					break
				}
			}
			if realNode.IsNil() {
				t.Fatalf(`%s: no real gr_line with stroke type "solid" found`, tt.file)
			}

			startX, startY, endX, endY, width, layer, err := GraphicFields(realNode)
			if err != nil {
				t.Fatalf("GraphicFields: %v", err)
			}
			identity := NodeIdentity(realNode)
			if identity == "" {
				t.Fatalf("%s: real gr_line has no identity", tt.file)
			}

			built := doc.NewGraphic(startX, startY, endX, endY, width, layer, identity, style, shape)

			want := strings.TrimPrefix(SerializeNode(realNode), realNode.Leading())
			got := SerializeNode(built)
			if got != want {
				t.Errorf("%s: NewGraphic output does not byte-match the real gr_line it was reconstructed from:\ngot:  %q\nwant: %q", tt.file, got, want)
			}
		})
	}
}

// TestNewTextMatchesRealCorpusShape is TestNewGraphicMatchesRealCorpusShape's
// counterpart for NewText -- see NewText's own doc comment for the real,
// corpus-verified forced-leading override its (effects ...) child needs
// (the same forced-depth-2 pattern as gr_line's stroke), plus the
// separate, gr_text-specific "always include a zero angle" override its
// own (at ...) child needs in 8.0+ documents.
//
// Only matches against a real gr_text whose (effects ...) is exactly
// (font (size H H) (thickness T)) with no (justify ...) sibling and no
// (face ...)/(bold ...) inside font -- NewText never writes any of those,
// so a real gr_text carrying them would fail on a field NewText was never
// asked to reproduce, not on shape.
func TestNewTextMatchesRealCorpusShape(t *testing.T) {
	tests := []struct {
		file          string
		wantMultiline bool
	}{
		{"medium.kicad_pcb", false},
		{"small.kicad_pcb", true},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			doc := parseCorpusBoard(t, tt.file)
			root := doc.Root()
			shape := DetectNodeShape(root)
			if shape.Multiline != tt.wantMultiline {
				t.Fatalf("DetectNodeShape(%s).Multiline = %v, want %v", tt.file, shape.Multiline, tt.wantMultiline)
			}
			style := DetectIdentityStyle(root)

			var realNode Node
			for c := range root.Children() {
				if c.Kind() != KindList || c.Head() != "gr_text" {
					continue
				}
				effects := c.Child("effects")
				if effects.IsNil() || effects.NumChildren() != 2 {
					continue // has a (justify ...) sibling NewText never writes
				}
				font := effects.Child("font")
				if font.IsNil() || font.NumChildren() != 3 {
					continue // has (face ...)/(bold ...) NewText never writes
				}
				realNode = c
				break
			}
			if realNode.IsNil() {
				t.Fatalf(`%s: no real gr_text with a plain (font (size ..) (thickness ..)), no justify/face/bold, found`, tt.file)
			}

			text, x, y, angle, layer, height, thickness, err := TextFields(realNode)
			if err != nil {
				t.Fatalf("TextFields: %v", err)
			}
			identity := NodeIdentity(realNode)
			if identity == "" {
				t.Fatalf("%s: real gr_text has no identity", tt.file)
			}

			built := doc.NewText(text, x, y, angle, layer, height, thickness, identity, style, shape)

			want := strings.TrimPrefix(SerializeNode(realNode), realNode.Leading())
			got := SerializeNode(built)
			if got != want {
				t.Errorf("%s: NewText output does not byte-match the real gr_text it was reconstructed from:\ngot:  %q\nwant: %q", tt.file, got, want)
			}
		})
	}
}

// readZonePoints reads a real (pts (xy X Y) ...) node's points, the
// test-side inverse of ptsNode -- used to reconstruct a real zone's exact
// outline/filled-region coordinates rather than hand-typing plausible
// ones.
func readZonePoints(t *testing.T, pts Node) []ZonePoint {
	t.Helper()
	var out []ZonePoint
	for c := range pts.Children() {
		if c.Kind() != KindList || c.Head() != "xy" {
			continue
		}
		x, err := parseFloatArg(c, 1, "test xy")
		if err != nil {
			t.Fatalf("reading real xy point: %v", err)
		}
		y, err := parseFloatArg(c, 2, "test xy")
		if err != nil {
			t.Fatalf("reading real xy point: %v", err)
		}
		out = append(out, ZonePoint{X: x, Y: y})
	}
	return out
}

// TestNewZoneMatchesRealCorpusShapePre80 reconstructs NewZone from a real
// pre-8.0 zone's own field values -- net/net_name/layer/hatch/priority/
// connect_pads/min_thickness/fill/outline/filled regions, all read off the
// real node -- and asserts the output is byte-for-byte identical to that
// real zone's own serialized form, INCLUDING its polygon and
// filled_polygon point lists. A full byte match is only asserted for the
// pre-8.0 case because pre-8.0 zones already write one (xy X Y) per line
// (verified: medium.kicad_pcb's own real zone, lines 18304-18364) --
// exactly what ptsNode still emits in both conventions (see ptsNode's own
// doc comment, OQ-1, for why the 8.0+ case can't get the same full-byte-
// match treatment: real 8.0+ zones pack multiple points per line, which
// this project deliberately does not replicate).
func TestNewZoneMatchesRealCorpusShapePre80(t *testing.T) {
	const file = "medium.kicad_pcb"
	doc := parseCorpusBoard(t, file)
	root := doc.Root()
	shape := DetectNodeShape(root)
	if shape.Multiline {
		t.Fatalf("DetectNodeShape(%s).Multiline = true, want false (pre-8.0)", file)
	}
	style := DetectIdentityStyle(root)

	var realNode Node
	for c := range root.Children() {
		if c.Kind() == KindList && c.Head() == "zone" && !c.Child("priority").IsNil() && !c.Child("filled_polygon").IsNil() {
			realNode = c
			break
		}
	}
	if realNode.IsNil() {
		t.Fatalf("%s: no real filled zone (with priority and at least one filled_polygon) found", file)
	}

	netNode := realNode.Child("net")
	netNameNode := realNode.Child("net_name")
	layerNode := realNode.Child("layer")
	hatchNode := realNode.Child("hatch")
	priorityNode := realNode.Child("priority")
	connectNode := realNode.Child("connect_pads")
	minThicknessNode := realNode.Child("min_thickness")
	fillNode := realNode.Child("fill")
	polygonNode := realNode.Child("polygon")
	if netNode.IsNil() || netNameNode.IsNil() || layerNode.IsNil() || hatchNode.IsNil() ||
		priorityNode.IsNil() || connectNode.IsNil() || minThicknessNode.IsNil() || fillNode.IsNil() || polygonNode.IsNil() {
		t.Fatalf("%s: real zone missing an expected field -- fixture assumption broken", file)
	}

	net, err := strconv.Atoi(AtomValue(netNode.ChildAt(1)))
	if err != nil {
		t.Fatalf("parsing real zone's net code: %v", err)
	}
	netName := unquoteKiCadString(netNameNode.ChildAt(1).Raw())
	layer := unquoteKiCadString(layerNode.ChildAt(1).Raw())
	hatchEdge, err := parseFloatArg(hatchNode, 2, "test hatch")
	if err != nil {
		t.Fatalf("parsing real zone's hatch edge: %v", err)
	}
	priority, err := strconv.Atoi(AtomValue(priorityNode.ChildAt(1)))
	if err != nil {
		t.Fatalf("parsing real zone's priority: %v", err)
	}
	connectPadsSolid := connectNode.NumChildren() == 3 && AtomValue(connectNode.ChildAt(1)) == "yes"
	clearanceNode := connectNode.Child("clearance")
	if clearanceNode.IsNil() {
		t.Fatalf("%s: real zone's connect_pads has no clearance", file)
	}
	clearance, err := parseFloatArg(clearanceNode, 1, "test clearance")
	if err != nil {
		t.Fatalf("parsing real zone's clearance: %v", err)
	}
	minThickness, err := parseFloatArg(minThicknessNode, 1, "test min_thickness")
	if err != nil {
		t.Fatalf("parsing real zone's min_thickness: %v", err)
	}
	thermalGapNode := fillNode.Child("thermal_gap")
	thermalBridgeNode := fillNode.Child("thermal_bridge_width")
	if thermalGapNode.IsNil() || thermalBridgeNode.IsNil() {
		t.Fatalf("%s: real zone's fill missing thermal_gap/thermal_bridge_width", file)
	}
	thermalGap, err := parseFloatArg(thermalGapNode, 1, "test thermal_gap")
	if err != nil {
		t.Fatalf("parsing real zone's thermal_gap: %v", err)
	}
	thermalBridgeWidth, err := parseFloatArg(thermalBridgeNode, 1, "test thermal_bridge_width")
	if err != nil {
		t.Fatalf("parsing real zone's thermal_bridge_width: %v", err)
	}
	identity := NodeIdentity(realNode)
	if identity == "" {
		t.Fatalf("%s: real zone has no identity", file)
	}

	ptsNode := polygonNode.Child("pts")
	if ptsNode.IsNil() {
		t.Fatalf("%s: real zone's polygon has no pts", file)
	}
	outline := readZonePoints(t, ptsNode)

	var filledRings [][]ZonePoint
	for c := range realNode.Children() {
		if c.Kind() != KindList || c.Head() != "filled_polygon" {
			continue
		}
		fpPts := c.Child("pts")
		if fpPts.IsNil() {
			t.Fatalf("%s: real filled_polygon has no pts", file)
		}
		filledRings = append(filledRings, readZonePoints(t, fpPts))
	}
	if len(filledRings) == 0 {
		t.Fatalf("%s: real zone has no filled_polygon rings -- fixture assumption broken", file)
	}

	built := doc.NewZone(net, netName, layer, identity, style, hatchEdge, priority, connectPadsSolid,
		clearance, minThickness, thermalGap, thermalBridgeWidth, outline, filledRings, false, shape)

	want := strings.TrimPrefix(SerializeNode(realNode), realNode.Leading())
	got := SerializeNode(built)
	if got != want {
		t.Errorf("%s: NewZone output does not byte-match the real zone it was reconstructed from:\ngot:  %q\nwant: %q", file, got, want)
	}
}

// TestNewZoneMatchesRealCorpusShape8_0Plus is
// TestNewZoneMatchesRealCorpusShapePre80's 8.0+ counterpart. A full byte
// match isn't possible here (see ptsNode's OQ-1: real 8.0+ zones pack
// multiple points per line, this project doesn't replicate that), so this
// asserts a byte match up to (but excluding) the (polygon ...) child --
// i.e. every field this function's own doc comment claims is version-
// aware (net/net_name/layer/identity/hatch/priority/connect_pads/
// clearance/min_thickness/filled_areas_thickness/fill/thermal_gap/
// thermal_bridge_width) -- plus a separate check that polygon's and
// filled_polygon's own attach/close leadings (not their internal point
// packing) match the real ones too.
func TestNewZoneMatchesRealCorpusShape8_0Plus(t *testing.T) {
	const file = "bitaxeGamma.kicad_pcb"
	doc := parseCorpusBoard(t, file)
	root := doc.Root()
	shape := DetectNodeShape(root)
	if !shape.Multiline {
		t.Fatalf("DetectNodeShape(%s).Multiline = false, want true (8.0+)", file)
	}
	style := DetectIdentityStyle(root)

	var realNode Node
	for c := range root.Children() {
		if c.Kind() == KindList && c.Head() == "zone" && !c.Child("priority").IsNil() && !c.Child("filled_polygon").IsNil() {
			realNode = c
			break
		}
	}
	if realNode.IsNil() {
		t.Fatalf("%s: no real filled zone (with priority and at least one filled_polygon) found", file)
	}

	netNode := realNode.Child("net")
	netNameNode := realNode.Child("net_name")
	layerNode := realNode.Child("layer")
	hatchNode := realNode.Child("hatch")
	priorityNode := realNode.Child("priority")
	connectNode := realNode.Child("connect_pads")
	minThicknessNode := realNode.Child("min_thickness")
	fillNode := realNode.Child("fill")
	polygonNode := realNode.Child("polygon")
	if netNode.IsNil() || netNameNode.IsNil() || layerNode.IsNil() || hatchNode.IsNil() ||
		priorityNode.IsNil() || connectNode.IsNil() || minThicknessNode.IsNil() || fillNode.IsNil() || polygonNode.IsNil() {
		t.Fatalf("%s: real zone missing an expected field -- fixture assumption broken", file)
	}

	net, err := strconv.Atoi(AtomValue(netNode.ChildAt(1)))
	if err != nil {
		t.Fatalf("parsing real zone's net code: %v", err)
	}
	netName := unquoteKiCadString(netNameNode.ChildAt(1).Raw())
	layer := unquoteKiCadString(layerNode.ChildAt(1).Raw())
	hatchEdge, err := parseFloatArg(hatchNode, 2, "test hatch")
	if err != nil {
		t.Fatalf("parsing real zone's hatch edge: %v", err)
	}
	priority, err := strconv.Atoi(AtomValue(priorityNode.ChildAt(1)))
	if err != nil {
		t.Fatalf("parsing real zone's priority: %v", err)
	}
	connectPadsSolid := connectNode.NumChildren() == 3 && AtomValue(connectNode.ChildAt(1)) == "yes"
	clearanceNode := connectNode.Child("clearance")
	if clearanceNode.IsNil() {
		t.Fatalf("%s: real zone's connect_pads has no clearance", file)
	}
	clearance, err := parseFloatArg(clearanceNode, 1, "test clearance")
	if err != nil {
		t.Fatalf("parsing real zone's clearance: %v", err)
	}
	minThickness, err := parseFloatArg(minThicknessNode, 1, "test min_thickness")
	if err != nil {
		t.Fatalf("parsing real zone's min_thickness: %v", err)
	}
	thermalGapNode := fillNode.Child("thermal_gap")
	thermalBridgeNode := fillNode.Child("thermal_bridge_width")
	if thermalGapNode.IsNil() || thermalBridgeNode.IsNil() {
		t.Fatalf("%s: real zone's fill missing thermal_gap/thermal_bridge_width", file)
	}
	thermalGap, err := parseFloatArg(thermalGapNode, 1, "test thermal_gap")
	if err != nil {
		t.Fatalf("parsing real zone's thermal_gap: %v", err)
	}
	thermalBridgeWidth, err := parseFloatArg(thermalBridgeNode, 1, "test thermal_bridge_width")
	if err != nil {
		t.Fatalf("parsing real zone's thermal_bridge_width: %v", err)
	}
	identity := NodeIdentity(realNode)
	if identity == "" {
		t.Fatalf("%s: real zone has no identity", file)
	}

	ptsNode := polygonNode.Child("pts")
	if ptsNode.IsNil() {
		t.Fatalf("%s: real zone's polygon has no pts", file)
	}
	outline := readZonePoints(t, ptsNode)

	var realFilledPolygon Node
	var filledRings [][]ZonePoint
	for c := range realNode.Children() {
		if c.Kind() != KindList || c.Head() != "filled_polygon" {
			continue
		}
		realFilledPolygon = c
		fpPts := c.Child("pts")
		if fpPts.IsNil() {
			t.Fatalf("%s: real filled_polygon has no pts", file)
		}
		filledRings = append(filledRings, readZonePoints(t, fpPts))
		break // only need one ring for this shape check
	}
	if realFilledPolygon.IsNil() {
		t.Fatalf("%s: real zone has no filled_polygon rings -- fixture assumption broken", file)
	}

	built := doc.NewZone(net, netName, layer, identity, style, hatchEdge, priority, connectPadsSolid,
		clearance, minThickness, thermalGap, thermalBridgeWidth, outline, filledRings, false, shape)

	wantFull := strings.TrimPrefix(SerializeNode(realNode), realNode.Leading())
	gotFull := SerializeNode(built)

	idx := strings.Index(wantFull, "(polygon")
	if idx < 0 {
		t.Fatalf("%s: real zone's own serialized form has no (polygon -- fixture assumption broken", file)
	}
	wantSkeleton := wantFull[:idx]
	gotIdx := strings.Index(gotFull, "(polygon")
	if gotIdx < 0 {
		t.Fatalf("built zone has no (polygon child at all")
	}
	gotSkeleton := gotFull[:gotIdx]
	if gotSkeleton != wantSkeleton {
		t.Errorf("%s: NewZone's skeleton (every field before polygon) does not byte-match the real zone:\ngot:  %q\nwant: %q", file, gotSkeleton, wantSkeleton)
	}

	builtPolygon := built.Child("polygon")
	if builtPolygon.IsNil() {
		t.Fatal("built zone has no polygon child")
	}
	if builtPolygon.Leading() != polygonNode.Leading() {
		t.Errorf("%s: built polygon's own Leading = %q, want %q (real zone's own polygon attach point)", file, builtPolygon.Leading(), polygonNode.Leading())
	}
	if builtPolygon.Trailing() != polygonNode.Trailing() {
		t.Errorf("%s: built polygon's own Trailing = %q, want %q (real zone's own polygon close)", file, builtPolygon.Trailing(), polygonNode.Trailing())
	}

	var builtFilledPolygon Node
	for c := range built.Children() {
		if c.Kind() == KindList && c.Head() == "filled_polygon" {
			builtFilledPolygon = c
			break
		}
	}
	if builtFilledPolygon.IsNil() {
		t.Fatal("built zone has no filled_polygon child")
	}
	if builtFilledPolygon.Leading() != realFilledPolygon.Leading() {
		t.Errorf("%s: built filled_polygon's own Leading = %q, want %q (real zone's own filled_polygon attach point)", file, builtFilledPolygon.Leading(), realFilledPolygon.Leading())
	}
	if builtFilledPolygon.Trailing() != realFilledPolygon.Trailing() {
		t.Errorf("%s: built filled_polygon's own Trailing = %q, want %q (real zone's own filled_polygon close)", file, builtFilledPolygon.Trailing(), realFilledPolygon.Trailing())
	}
	builtLayerInFP := builtFilledPolygon.Child("layer")
	realLayerInFP := realFilledPolygon.Child("layer")
	if builtLayerInFP.IsNil() || realLayerInFP.IsNil() {
		t.Fatal("filled_polygon missing its own layer child")
	}
	if builtLayerInFP.Leading() != realLayerInFP.Leading() {
		t.Errorf("%s: built filled_polygon's (layer ...) Leading = %q, want %q", file, builtLayerInFP.Leading(), realLayerInFP.Leading())
	}
}

// TestNewGraphicTextZoneRoundTripAgainstRealDocuments is item 4's own
// "not synthetic hand-built ASTs only" round-trip requirement, mirroring
// TestCreateSegmentThenDeleteRoundTripsToOriginal/
// TestNewViaRoundTripsAfterDelete but for the three constructors this
// task actually fixes -- against a REAL pre-8.0 document
// (medium.kicad_pcb) and a REAL 8.0+ document (bitaxeGamma.kicad_pcb),
// not just the synthetic fixtures internal/session's own create_*_test.go
// files use. Confirms AppendTopLevel's own indentation-matching logic
// (which copies the previous last top-level child's Leading) still
// produces a node that RemoveChild can cleanly excise back to the
// original bytes, for both real conventions and all three kinds.
func TestNewGraphicTextZoneRoundTripAgainstRealDocuments(t *testing.T) {
	for _, file := range []string{"medium.kicad_pcb", "bitaxeGamma.kicad_pcb"} {
		t.Run(file, func(t *testing.T) {
			doc := parseCorpusBoard(t, file)
			root := doc.Root()
			style := DetectIdentityStyle(root)
			shape := DetectNodeShape(root)
			original := Serialize(doc)

			nodes := []Node{
				doc.NewGraphic(10, 20, 30, 20, 0.15, "Edge.Cuts", NewUUID(), style, shape),
				doc.NewText("hello", 5, 5, 0, "F.SilkS", 1, 0.15, NewUUID(), style, shape),
				doc.NewZone(1, "GND", "F.Cu", NewUUID(), style, 0.5, 0, false, 0.2, 0.15, 0.2, 0.4,
					[]ZonePoint{{X: 0, Y: 0}, {X: 10, Y: 0}, {X: 10, Y: 10}, {X: 0, Y: 10}}, nil, false, shape),
			}
			for _, n := range nodes {
				AppendTopLevel(root, n)
			}
			withNodes := Serialize(doc)
			if withNodes == original {
				t.Fatal("Serialize after appending gr_line/gr_text/zone is identical to the original -- nothing was written")
			}

			// Remove in reverse append order, same discipline as an undo
			// stack unwinding a batch of creates.
			for i := len(nodes) - 1; i >= 0; i-- {
				if _, ok := RemoveChild(root, nodes[i]); !ok {
					t.Fatalf("RemoveChild did not find appended node %d (%s)", i, nodes[i].Head())
				}
			}
			restored := Serialize(doc)
			if restored != original {
				t.Errorf("%s: create-then-delete of gr_line/gr_text/zone did not round-trip to the original", file)
			}
		})
	}
}
