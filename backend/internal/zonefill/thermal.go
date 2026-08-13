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
// The pad's own footprint (radius padRadius) is always excluded, as its
// own separate hole ring, regardless of spoke angle — spokes are copper
// bridges that connect to the *outside* of the pad, they never cut into
// the pad itself. The annulus between padRadius and padRadius+gap is, by
// default, also entirely excluded; spokeCount radial copper bridges of
// width spokeWidth cut through that annulus at evenly-spaced angles
// starting at spokeAngleDeg, leaving spokeCount separate annulus-sector
// hole "wedges", one for each angular gap between consecutive spokes.
// Fill's caller therefore gets spokeCount+1 rings back: the pad disc plus
// the spokeCount gap wedges.
//
// An earlier version of this function spanned each wedge from the pad
// *center* out to the gap boundary instead of from padRadius outward.
// That let each spoke's filled sliver narrow to zero width as it
// approached the center, at exactly the same point every other spoke's
// sliver also narrowed to — which produced a real, caught bug: with
// spokeCount>1, the "filled" spokes were only connected to each other (and
// to the surrounding pour) through that single degenerate center point,
// which a bounded-resolution raster (see islands.go) cannot reliably
// resolve, fragmenting what should be one connected fill into several
// spurious islands (see fill_test.go's TestFillThermalObstacleProducesSpokeFragments,
// which caught this directly: Fill briefly returned 6 raster-fragmented
// regions for what should be exactly 1). Splitting the pad's own footprint
// out as its own always-excluded disc, independent of spoke angle, is
// what a real thermal-relief pad actually looks like and removes the
// degenerate pinch point entirely.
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

	arcPoint := func(radius, angle float64) Point {
		return Point{X: center.X + radius*math.Cos(angle), Y: center.Y + radius*math.Sin(angle)}
	}
	arcPoints := func(radius, from, to float64) []Point {
		steps := int(math.Ceil(math.Abs(to-from) / (2 * math.Pi) * float64(arcSegments)))
		if steps < 1 {
			steps = 1
		}
		pts := make([]Point, 0, steps+1)
		for s := 0; s <= steps; s++ {
			a := from + (to-from)*float64(s)/float64(steps)
			pts = append(pts, arcPoint(radius, a))
		}
		return pts
	}

	baseAngle := spokeAngleDeg * math.Pi / 180
	// The pad's own footprint is always excluded, independent of spoke
	// angle — see the doc comment above for why this has to be a separate
	// ring rather than part of any wedge.
	holes := make([]Ring, 0, spokeCount+1)
	holes = append(holes, CircleRing(center, padRadius, arcSegments))

	for i := 0; i < spokeCount; i++ {
		spokeAngle := baseAngle + angleStep*float64(i)
		nextSpokeAngle := baseAngle + angleStep*float64(i+1)
		wedgeStart := spokeAngle + halfAngle
		wedgeEnd := nextSpokeAngle - halfAngle

		// An annulus sector: out along the inner (pad) radius from start
		// to end, then back along the outer (gap) radius from end to
		// start, closing the ring.
		var ring Ring
		ring = append(ring, arcPoints(padRadius, wedgeStart, wedgeEnd)...)
		ring = append(ring, arcPoints(outerRadius, wedgeEnd, wedgeStart)...)
		holes = append(holes, ring)
	}
	return holes, nil
}
