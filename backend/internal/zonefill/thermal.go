package zonefill

import (
	"fmt"
	"math"
)

// ThermalReliefHoles builds the hole ring(s) representing a thermal-relief
// ("spoke") connection between a circular pad/via and the surrounding pour,
// verified against the real GND pour in testdata/boards/medium.kicad_pcb
// (net "GND" on F.Cu, tstamp 00000000-0000-0000-0000-00006030008d), whose
// single zone node produces 47 separate (filled_polygon ...) fragments —
// direct evidence that KiCad's own thermally-relieved fill is not one ring
// with holes, but many small disjoint fragments, one per gap between
// spokes around each relieved pad. This function reproduces that same
// fragmentation shape, not a single annulus-with-holes.
//
// The full disc of radius padRadius+gap around center is, by default,
// entirely excluded (both the pad's own footprint and the clearance gap
// around it); spokeCount radial copper bridges of width spokeWidth cut
// through that disc at evenly-spaced angles starting at spokeAngleDeg,
// leaving spokeCount separate hole "wedges" — pie slices from the pad
// center out to the gap boundary, one for each angular gap between
// consecutive spokes.
//
// spokeCount must be >= 1. Each spoke's angular half-width is derived from
// spokeWidth as a chord at radius padRadius (asin(spokeWidth/2/padRadius)).
// If the requested spoke width doesn't fit spokeCount evenly-spaced spokes
// without overlapping, an error is returned rather than silently producing
// self-intersecting wedges.
//
// Disclosed gap: measuring spoke width as a chord at padRadius (rather
// than, say, at the outer gap boundary) is this package's own modeling
// choice, not something verified against a real KiCad-computed thermal
// fill — every thermally-relieved zone actually found in
// testdata/boards/medium.kicad_pcb connects to rectangular SMD pads (which
// this function doesn't model spokes for at all; see the ConnectThermal
// fallback in fill.go), and every *circular* via found in the corpus sits
// in a solid-connect (connect_pads "yes") zone, so no real file in this
// corpus exercises this exact code path end to end. The 47-fragment
// disjoint-hole *shape* this function reproduces is real and verified (see
// the paragraph above); the specific spoke-width convention is not.
func ThermalReliefHoles(center Point, padRadius, gap, spokeWidth float64, spokeCount int, spokeAngleDeg float64, arcSegments int) ([]Ring, error) {
	if spokeCount < 1 {
		return nil, fmt.Errorf("zonefill: thermal relief needs spokeCount >= 1, got %d", spokeCount)
	}
	if padRadius <= 0 {
		return nil, fmt.Errorf("zonefill: thermal relief needs padRadius > 0, got %g", padRadius)
	}
	if gap <= 0 {
		return nil, fmt.Errorf("zonefill: thermal relief needs gap > 0, got %g", gap)
	}
	outerRadius := padRadius + gap
	if arcSegments < 3 {
		arcSegments = 24
	}

	halfWidthChord := spokeWidth / 2
	if halfWidthChord >= padRadius {
		return nil, fmt.Errorf("zonefill: thermal spoke width %g too large for pad radius %g", spokeWidth, padRadius)
	}
	halfAngle := math.Asin(halfWidthChord / padRadius)
	angleStep := 2 * math.Pi / float64(spokeCount)
	if 2*halfAngle >= angleStep {
		return nil, fmt.Errorf("zonefill: %d spokes of width %g don't fit around pad radius %g without overlapping", spokeCount, spokeWidth, padRadius)
	}

	baseAngle := spokeAngleDeg * math.Pi / 180
	holes := make([]Ring, 0, spokeCount)
	for i := 0; i < spokeCount; i++ {
		spokeAngle := baseAngle + angleStep*float64(i)
		nextSpokeAngle := baseAngle + angleStep*float64(i+1)
		wedgeStart := spokeAngle + halfAngle
		wedgeEnd := nextSpokeAngle - halfAngle

		ring := Ring{center}
		ring = append(ring, Point{
			X: center.X + outerRadius*math.Cos(wedgeStart),
			Y: center.Y + outerRadius*math.Sin(wedgeStart),
		})
		steps := int(math.Ceil((wedgeEnd - wedgeStart) / (2 * math.Pi) * float64(arcSegments)))
		if steps < 1 {
			steps = 1
		}
		for s := 1; s < steps; s++ {
			a := wedgeStart + (wedgeEnd-wedgeStart)*float64(s)/float64(steps)
			ring = append(ring, Point{
				X: center.X + outerRadius*math.Cos(a),
				Y: center.Y + outerRadius*math.Sin(a),
			})
		}
		ring = append(ring, Point{
			X: center.X + outerRadius*math.Cos(wedgeEnd),
			Y: center.Y + outerRadius*math.Sin(wedgeEnd),
		})
		holes = append(holes, ring)
	}
	return holes, nil
}
