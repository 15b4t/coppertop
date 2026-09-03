package zonefill

import (
	"math"
	"strings"
	"testing"
)

// rectOutline returns a simple rectangle outline (CCW).
func rectOutline(x0, y0, x1, y1 float64) Ring {
	return Ring{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
}

// TestFillRectangleWithCenterPad is the basic synthetic case the task
// calls out explicitly: a simple rectangle outline with one clearance pad
// in the middle, verifying the resulting hole shape and that no area is
// lost or gained beyond that one real exclusion.
func TestFillRectangleWithCenterPad(t *testing.T) {
	outline := rectOutline(0, 0, 20, 20)
	pad := Obstacle{
		Name:       "U1 pad 1",
		Shape:      ShapeCircle,
		Center:     Point{10, 10},
		Radius:     1,
		Connection: ConnectNone,
		Clearance:  0.2,
	}
	res, err := Fill(Input{
		Layer:     "F.Cu",
		Outline:   outline,
		Obstacles: []Obstacle{pad},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	if res.DroppedIslands != 0 {
		t.Fatalf("DroppedIslands = %d, want 0", res.DroppedIslands)
	}
	if len(res.Regions) != 1 {
		t.Fatalf("Regions = %d, want 1", len(res.Regions))
	}
	region := res.Regions[0]
	if !ringEqual(region.Outer, outline.CCW()) {
		t.Fatalf("Outer should be the exact original outline unchanged (no raster involved for the non-split case), got %v", region.Outer)
	}
	if len(region.Holes) != 1 {
		t.Fatalf("Holes = %d, want 1", len(region.Holes))
	}

	// The hole must be the exact Minkowski-sum expansion of the pad by its
	// clearance -- same identity TestExpandMatchesMinkowskiSumArea checks
	// directly, applied here through the full Fill() pipeline.
	padRing := CircleRing(pad.Center, pad.Radius, 32)
	wantHoleArea := padRing.AbsArea() + padRing.Perimeter()*pad.Clearance + math.Pi*pad.Clearance*pad.Clearance
	gotHoleArea := region.Holes[0].AbsArea()
	if math.Abs(gotHoleArea-wantHoleArea)/wantHoleArea > 0.01 {
		t.Fatalf("hole area = %v, want ~%v", gotHoleArea, wantHoleArea)
	}

	wantFilledArea := outline.AbsArea() - gotHoleArea
	gotFilledArea := region.Outer.AbsArea() - region.Holes[0].AbsArea()
	if math.Abs(gotFilledArea-wantFilledArea) > 1e-6 {
		t.Fatalf("filled area = %v, want %v", gotFilledArea, wantFilledArea)
	}
}

// TestFillObstacleOutsideOutlineIsIgnored checks that an obstacle with no
// spatial relationship to the pour produces no hole and no warning.
func TestFillObstacleOutsideOutlineIsIgnored(t *testing.T) {
	res, err := Fill(Input{
		Outline: rectOutline(0, 0, 10, 10),
		Obstacles: []Obstacle{{
			Shape: ShapeCircle, Center: Point{100, 100}, Radius: 1,
			Connection: ConnectNone, Clearance: 0.2,
		}},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Regions) != 1 || len(res.Regions[0].Holes) != 0 {
		t.Fatalf("expected 1 region with no holes, got %+v", res.Regions)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
}

// TestFillObstacleStraddlingBoundaryIsClippedExactly is the regression test
// for the fixed boundary-skip bug: a convex clearance-ring hole that only
// partially overlaps the outline is now clipped to the exact in-bounds
// portion (Sutherland-Hodgman via ClipConvex) rather than dropped entirely.
// This is the actual electrical-short scenario the old behavior created --
// a point that sits inside BOTH the outline and the obstacle's clearance
// ring must now be excluded from the fill (not silently left as copper).
func TestFillObstacleStraddlingBoundaryIsClippedExactly(t *testing.T) {
	// Circle centered exactly on the outline's left edge (x=0), radius 1,
	// clearance 0.2 -- expanded radius 1.2, so roughly half the clearance
	// ring sits outside the outline (x<0) and half sits inside (x in
	// [0,1.2]). Old behavior: entire hole dropped, "wrongly filled" region
	// (0, 5) is a real point that would have been reported as copper even
	// though it's within 0.2mm of the obstacle's own edge.
	outline := rectOutline(0, 0, 10, 10)
	obstacle := Obstacle{
		Name: "edge pad", Shape: ShapeCircle, Center: Point{0, 5}, Radius: 1,
		Connection: ConnectNone, Clearance: 0.2,
	}
	res, err := Fill(Input{
		Outline:   outline,
		Obstacles: []Obstacle{obstacle},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("a convex boundary-straddling hole should clip exactly with no warning, got %v", res.Warnings)
	}
	if res.Degraded {
		t.Fatal("an exactly-clipped convex hole is not a degraded outcome")
	}
	if len(res.Regions) != 1 || len(res.Regions[0].Holes) != 1 {
		t.Fatalf("expected exactly 1 region with 1 (clipped) hole, got %+v", res.Regions)
	}
	hole := res.Regions[0].Holes[0]

	// The dangerous point: well inside the obstacle's own clearance ring
	// (distance ~0.7mm from center (0,5), less than the 1.2mm expanded
	// radius) and well inside the outline. Before this fix, Fill's holes
	// list was empty here, so this point would have been reported as
	// filled copper -- a real copper-to-copper short if this obstacle is
	// on a different net. It must now be excluded.
	dangerPoint := Point{0.5, 5}
	if !hole.Contains(dangerPoint) {
		t.Fatalf("clipped hole should contain the danger point %v (this is the exact bug the boundary-skip fix closes), hole=%v", dangerPoint, hole)
	}
	region := res.Regions[0]
	if region.Outer.Contains(dangerPoint) && hole.Contains(dangerPoint) {
		// Confirms the point really would be "filled" (inside Outer) if
		// holes were ignored -- i.e. this is a real exclusion, not a
		// vacuous check against a point already outside the outer ring.
	} else {
		t.Fatalf("danger point %v must be inside Outer (so ignoring the hole would wrongly report it as filled)", dangerPoint)
	}

	// Sanity: the clipped hole's area should be roughly half the full
	// expanded-circle area (the half that falls inside x>=0), not the full
	// circle (that would mean clipping did nothing) and not zero (that
	// would mean it was wrongly dropped).
	fullCircle := CircleRing(obstacle.Center, obstacle.Radius, 64)
	fullExpandedArea := fullCircle.AbsArea() + fullCircle.Perimeter()*obstacle.Clearance + math.Pi*obstacle.Clearance*obstacle.Clearance
	gotArea := hole.AbsArea()
	if gotArea <= fullExpandedArea*0.3 || gotArea >= fullExpandedArea*0.7 {
		t.Fatalf("clipped hole area = %v, want roughly half of the full expanded circle area %v", gotArea, fullExpandedArea)
	}
}

// TestFillObstacleStraddlingBoundaryNonConvexStillSkipped checks the one
// remaining last-resort conservative path: a NON-convex hole (only a
// ThermalReliefHoles spoke-gap wedge can be non-convex -- see IsConvex's
// doc comment) that straddles the outline boundary still falls back to the
// old skip-and-warn behavior, since Sutherland-Hodgman requires a convex
// clip polygon. This is deliberately positioned so the via's own thermal
// pad disc (always convex, always fully inside the outline here) clips/
// contains fine, but one spoke-gap wedge pokes outside the outline.
func TestFillObstacleStraddlingBoundaryNonConvexStillSkipped(t *testing.T) {
	// Outline is a 10x10 square from (0,0); the via sits near the right
	// edge so its thermal annulus (padRadius+gap) straddles x=10 and at
	// least one spoke-gap wedge (non-convex) crosses the boundary.
	outline := rectOutline(0, 0, 10, 10)
	res, err := Fill(Input{
		Outline: outline,
		Obstacles: []Obstacle{{
			Name: "edge via", Shape: ShapeCircle, Center: Point{9.5, 5}, Radius: 0.5,
			Connection: ConnectThermal, Clearance: 0.3,
		}},
		Thermal: ThermalStyle{SpokeCount: 4, SpokeWidth: 0.3, SpokeAngleDeg: 45},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected at least one warning for the non-convex boundary-straddling wedge")
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "edge via") && strings.Contains(w, "not convex") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a warning naming the obstacle and explaining the non-convex fallback, got %v", res.Warnings)
	}
	if !res.Degraded {
		t.Fatal("a non-convex boundary-straddling skip is a real degraded outcome")
	}
}

// TestFillThermalObstacleProducesSpokeFragments integration-tests
// ConnectThermal through the full Fill() entry point (ThermalReliefHoles
// itself is unit-tested directly in thermal_test.go): a circular via in
// the middle of a pour, thermally relieved, should turn into SpokeCount
// separate hole fragments, matching the real disjoint-fragment character
// verified against medium.kicad_pcb's GND pour in fill_corpus_test.go.
func TestFillThermalObstacleProducesSpokeFragments(t *testing.T) {
	res, err := Fill(Input{
		Outline: rectOutline(0, 0, 20, 20),
		Obstacles: []Obstacle{{
			Name: "via1", Shape: ShapeCircle, Center: Point{10, 10}, Radius: 0.75,
			Connection: ConnectThermal, Clearance: 0.25,
		}},
		Thermal: ThermalStyle{SpokeCount: 4, SpokeWidth: 0.3, SpokeAngleDeg: 45},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Regions) != 1 {
		t.Fatalf("Regions = %d, want 1", len(res.Regions))
	}
	if len(res.Regions[0].Holes) != 5 {
		t.Fatalf("Holes = %d, want 5 (the via's own footprint + one per spoke gap)", len(res.Regions[0].Holes))
	}
}

// TestFillThermalOnRectFallsBackToSolidConnect checks the other disclosed
// gap, and the fix for it: thermal relief requested on a non-circular/oval
// obstacle (real rect/round-rect spokes aren't modeled) now solid-connects
// -- zero exclusion holes, the pad's own footprint merges into the pour --
// rather than the old, dangerous fallback (a spoke-less clearance ring,
// which fully isolated the pad from the pour it was supposed to connect
// to). A warning still names the obstacle and shape, since real thermal
// spokes remain unimplemented for this shape -- that's a disclosed
// precision gap, not a silent one.
func TestFillThermalOnRectFallsBackToSolidConnect(t *testing.T) {
	res, err := Fill(Input{
		Outline: rectOutline(0, 0, 20, 20),
		Obstacles: []Obstacle{{
			Name: "rect pad", Shape: ShapeRect, Center: Point{10, 10}, Width: 2, Height: 1,
			Connection: ConnectThermal, Clearance: 0.2,
		}},
		Thermal: ThermalStyle{SpokeCount: 4, SpokeWidth: 0.3},
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Regions[0].Holes) != 0 {
		t.Fatalf("Holes = %d, want 0 (solid-connect fallback: pad merges into the pour, no exclusion at all)", len(res.Regions[0].Holes))
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "rect pad") || !strings.Contains(res.Warnings[0], "solid-connected") {
		t.Fatalf("expected a fallback warning naming the obstacle and mentioning solid-connect, got %v", res.Warnings)
	}
	if !res.Degraded {
		t.Fatal("a shape thermal relief can't model is a real degraded outcome")
	}
}

// TestFillThermalTooSmallForSpokesFallsBackWithWarning is the real,
// frequently-hit case this project's own corpus (testdata/boards/
// medium.kicad_pcb's 0.45mm-size vias, common on any dense/HDI-style real
// board) actually exercises with the frontend's own default zone settings
// (thermal_bridge_width 0.4mm): a circular via too small for the
// configured spoke count/width to fit around without overlapping. Before
// this fallback existed, Fill (and therefore CreateZone, one layer up)
// failed outright for the WHOLE zone the instant it touched one such via --
// not just excluded that one via less precisely -- verified directly with
// a real session.CreateZone call against medium.kicad_pcb before this fix.
// Must degrade exactly like the non-circular-shape case above: a plain
// clearance ring, a named warning, never an error.
func TestFillThermalTooSmallForSpokesFallsBackWithWarning(t *testing.T) {
	res, err := Fill(Input{
		Outline: rectOutline(0, 0, 20, 20),
		Obstacles: []Obstacle{{
			// A real via radius (0.45mm size / 2 = 0.225) from
			// medium.kicad_pcb, too small for 4 spokes of the frontend's
			// own default 0.4mm thermal_bridge_width to fit around without
			// overlapping (verified: this exact combination NACK'd
			// invalid_params via a real WS session before this fix).
			Name: "small via", Shape: ShapeCircle, Center: Point{10, 10}, Radius: 0.225,
			Connection: ConnectThermal, Clearance: 0.2,
		}},
		Thermal: ThermalStyle{SpokeCount: 4, SpokeWidth: 0.4, SpokeAngleDeg: 45},
	})
	if err != nil {
		t.Fatalf("Fill: %v, want no error (must degrade, not fail the whole zone)", err)
	}
	if len(res.Regions) != 1 {
		t.Fatalf("Regions = %d, want 1", len(res.Regions))
	}
	if len(res.Regions[0].Holes) != 1 {
		t.Fatalf("Holes = %d, want 1 (spoke-less fallback, same shape as the non-circular fallback)", len(res.Regions[0].Holes))
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "small via") {
		t.Fatalf("expected a fallback warning naming the obstacle, got %v", res.Warnings)
	}
}

func TestFillRejectsDegenerateOutline(t *testing.T) {
	_, err := Fill(Input{Outline: Ring{{0, 0}, {1, 1}}})
	if err == nil {
		t.Fatal("expected an error for a 2-point outline")
	}
}

// dumbbellOutline returns a non-convex "dumbbell" shape: a 10x10 left
// block, a 5x10 right block, connected by a 10-wide, 2-tall bridge
// corridor -- the shape this package's island-removal path (islands.go)
// exists for: an obstacle (or obstacles) that fully spans the bridge's
// 2mm height physically disconnects the two blocks. total area = 100
// (left) + 50 (right) + 20 (bridge) = 170.
func dumbbellOutline() Ring {
	return Ring{
		{0, 0}, {10, 0}, {10, 4}, {20, 4}, {20, 0}, {25, 0},
		{25, 10}, {20, 10}, {20, 6}, {10, 6}, {10, 10}, {0, 10},
	}
}

// wallObstacle is a 2mm-wide rectangle spanning the bridge's full 2mm
// height (y 4 to 6) exactly, flush against the bridge's own top/bottom
// edges -- exercising the flush-touch-is-allowed fix in ContainsRing.
// Positioned at x 14-16, it fully severs the corridor: nothing in
// x < 14's reachable region can reach x > 16's without crossing this
// wall.
func wallObstacle() Obstacle {
	return Obstacle{
		Name: "severing wall", Shape: ShapeRect, Center: Point{15, 5},
		Width: 2, Height: 2, Connection: ConnectNone, Clearance: 0,
	}
}

func TestFillDumbbellOutlineSanity(t *testing.T) {
	if got := dumbbellOutline().AbsArea(); math.Abs(got-170) > 1e-9 {
		t.Fatalf("dumbbell area = %v, want 170 (sanity-checking the test fixture itself)", got)
	}
}

// TestFillSplitsIntoIslandsAndDropsSubThreshold is the task's explicit
// "thin sliver that should get removed as a sub-threshold island" case,
// generalized slightly: a wall obstacle severs the dumbbell into a 108mm²
// left piece (100 block + 8 remaining bridge) and a 58mm² right piece (50
// block + 8 remaining bridge). With MinIslandArea between the two, only
// the larger piece survives.
func TestFillSplitsIntoIslandsAndDropsSubThreshold(t *testing.T) {
	res, err := Fill(Input{
		Outline:       dumbbellOutline(),
		Obstacles:     []Obstacle{wallObstacle()},
		MinIslandArea: 80, // between 58 (right piece) and 108 (left piece)
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	if res.DroppedIslands != 1 {
		t.Fatalf("DroppedIslands = %d, want 1", res.DroppedIslands)
	}
	if len(res.Regions) != 1 {
		t.Fatalf("Regions = %d, want 1 (only the larger piece should survive)", len(res.Regions))
	}
	gotArea := res.Regions[0].Outer.AbsArea()
	wantArea := 108.0
	// Raster + Douglas-Peucker reconstruction of the surviving piece's
	// boundary is an approximation (see islands.go's doc comment); 2%
	// tolerance is generous relative to the chosen grid resolution.
	if math.Abs(gotArea-wantArea)/wantArea > 0.02 {
		t.Fatalf("surviving region area = %v, want ~%v", gotArea, wantArea)
	}
	// The surviving piece must be the LEFT one (centroid x < 14).
	if c := res.Regions[0].Outer.Centroid(); c.X >= 14 {
		t.Fatalf("surviving region centroid = %v, expected the left piece (x < 14)", c)
	}
}

// TestFillSplitKeepsBothIslandsWhenThresholdIsZero is the same severed
// dumbbell, but with no island-area floor: both disconnected pieces must
// survive, and their areas must sum to the outline's area minus the wall.
func TestFillSplitKeepsBothIslandsWhenThresholdIsZero(t *testing.T) {
	res, err := Fill(Input{
		Outline:       dumbbellOutline(),
		Obstacles:     []Obstacle{wallObstacle()},
		MinIslandArea: 0,
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if res.DroppedIslands != 0 {
		t.Fatalf("DroppedIslands = %d, want 0", res.DroppedIslands)
	}
	if len(res.Regions) != 2 {
		t.Fatalf("Regions = %d, want 2", len(res.Regions))
	}
	total := 0.0
	for _, r := range res.Regions {
		total += r.Outer.AbsArea()
	}
	wantTotal := 170.0 - 4.0 // outline minus the 2x2 wall
	if math.Abs(total-wantTotal)/wantTotal > 0.02 {
		t.Fatalf("total surviving area = %v, want ~%v", total, wantTotal)
	}
}

// TestFillSplitDropsBothIslandsWhenThresholdExceedsBoth checks the other
// end: a threshold above both pieces' areas drops everything.
func TestFillSplitDropsBothIslandsWhenThresholdExceedsBoth(t *testing.T) {
	res, err := Fill(Input{
		Outline:       dumbbellOutline(),
		Obstacles:     []Obstacle{wallObstacle()},
		MinIslandArea: 200,
	})
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if res.DroppedIslands != 2 {
		t.Fatalf("DroppedIslands = %d, want 2", res.DroppedIslands)
	}
	if len(res.Regions) != 0 {
		t.Fatalf("Regions = %d, want 0", len(res.Regions))
	}
}
