package zonefill

import (
	"math"
	"testing"
)

func squareRing() Ring {
	return Ring{{0, 0}, {10, 0}, {10, 10}, {0, 10}}
}

func TestRingArea(t *testing.T) {
	sq := squareRing()
	if got := sq.Area(); math.Abs(got-100) > 1e-9 {
		t.Fatalf("CCW square area = %v, want 100", got)
	}
	rev := sq.Reversed()
	if got := rev.Area(); math.Abs(got+100) > 1e-9 {
		t.Fatalf("CW square area = %v, want -100", got)
	}
	if got := sq.AbsArea(); math.Abs(got-100) > 1e-9 {
		t.Fatalf("AbsArea = %v, want 100", got)
	}
}

func TestRingPerimeter(t *testing.T) {
	sq := squareRing()
	if got := sq.Perimeter(); math.Abs(got-40) > 1e-9 {
		t.Fatalf("square perimeter = %v, want 40", got)
	}
}

func TestRingWinding(t *testing.T) {
	sq := squareRing()
	if sq.CCW().Area() <= 0 {
		t.Fatal("CCW() should return positive-area winding")
	}
	if sq.CW().Area() >= 0 {
		t.Fatal("CW() should return negative-area winding")
	}
	// CCW/CW on an already-correctly-wound ring should be a no-op copy.
	if !ringEqual(sq.CCW(), sq) {
		t.Fatal("CCW() on an already-CCW ring should not reorder points")
	}
}

func ringEqual(a, b Ring) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i].X-b[i].X) > 1e-9 || math.Abs(a[i].Y-b[i].Y) > 1e-9 {
			return false
		}
	}
	return true
}

func TestRingBounds(t *testing.T) {
	sq := squareRing()
	lo, hi := sq.Bounds()
	if lo != (Point{0, 0}) || hi != (Point{10, 10}) {
		t.Fatalf("Bounds() = %v, %v", lo, hi)
	}
}

func TestRingCentroid(t *testing.T) {
	sq := squareRing()
	c := sq.Centroid()
	if math.Abs(c.X-5) > 1e-9 || math.Abs(c.Y-5) > 1e-9 {
		t.Fatalf("Centroid() = %v, want (5,5)", c)
	}
}

func TestRingContains(t *testing.T) {
	sq := squareRing()
	cases := []struct {
		pt   Point
		want bool
	}{
		{Point{5, 5}, true},    // interior
		{Point{0, 0}, true},    // vertex
		{Point{5, 0}, true},    // on edge
		{Point{-1, 5}, false},  // outside
		{Point{15, 15}, false}, // outside
	}
	for _, c := range cases {
		if got := sq.Contains(c.pt); got != c.want {
			t.Errorf("Contains(%v) = %v, want %v", c.pt, got, c.want)
		}
	}
}

func TestRingContainsRing(t *testing.T) {
	sq := squareRing()
	inner := Ring{{2, 2}, {8, 2}, {8, 8}, {2, 8}}
	if !sq.ContainsRing(inner) {
		t.Fatal("fully-interior square should be contained")
	}
	straddling := Ring{{-2, -2}, {2, -2}, {2, 2}, {-2, 2}}
	if sq.ContainsRing(straddling) {
		t.Fatal("boundary-straddling square should not be reported as contained")
	}
	outside := Ring{{20, 20}, {22, 20}, {22, 22}, {20, 22}}
	if sq.ContainsRing(outside) {
		t.Fatal("fully-external square should not be reported as contained")
	}
}

// TestRingContainsRingFlushTouchIsAllowed checks that an inner ring
// running exactly flush along part of the outer boundary (sharing a whole
// edge segment, not just a point) still counts as contained -- this is a
// legitimate configuration (a clearance/thermal wall obstacle deliberately
// built to reach a corridor's edge exactly, as fill_test.go's island-split
// case does), and is distinct from a genuine crossing into the exterior.
func TestRingContainsRingFlushTouchIsAllowed(t *testing.T) {
	sq := squareRing() // (0,0)-(10,0)-(10,10)-(0,10)
	flush := Ring{{2, 0}, {8, 0}, {8, 3}, {2, 3}}
	if !sq.ContainsRing(flush) {
		t.Fatal("inner ring sharing a flush edge with the boundary should be contained")
	}
	tangentCircle := CircleRing(Point{5, 1}, 1, 32) // tangent to y=0 at (5,0)
	if !sq.ContainsRing(tangentCircle) {
		t.Fatal("inner ring tangent to the boundary at a single point should be contained")
	}
}

func TestSegmentsProperlyIntersect(t *testing.T) {
	// Crossing diagonals of a unit square.
	if !segmentsProperlyIntersect(Point{0, 0}, Point{10, 10}, Point{0, 10}, Point{10, 0}) {
		t.Fatal("crossing diagonals should intersect")
	}
	// Parallel, non-overlapping.
	if segmentsProperlyIntersect(Point{0, 0}, Point{10, 0}, Point{0, 5}, Point{10, 5}) {
		t.Fatal("parallel non-overlapping segments should not intersect")
	}
	// Sharing only an endpoint (touching, not crossing) — treated as
	// non-properly-intersecting since it's collinear-free and the
	// endpoint touch alone doesn't satisfy the strict straddle test.
	if segmentsProperlyIntersect(Point{0, 0}, Point{10, 0}, Point{10, 0}, Point{10, 10}) {
		t.Fatal("segments sharing only an endpoint at a bend should not be a proper intersection")
	}
}

// TestExpandMatchesMinkowskiSumArea checks Expand against the closed-form
// Minkowski-sum-with-a-disc area identity:
//
//	Area(Expand(r, d)) == Area(r) + Perimeter(r)*d + pi*d^2
//
// This holds exactly for any convex simple polygon offset outward with
// round joins, which is a much stronger check than eyeballing coordinates:
// it directly verifies the geometric meaning of "expand by clearance d",
// not just that Expand runs without panicking. The tolerance accounts only
// for arc tessellation (a finite-segment approximation of the round joins
// necessarily has very slightly less area than the true circular arc).
func TestExpandMatchesMinkowskiSumArea(t *testing.T) {
	cases := []struct {
		name string
		ring Ring
		d    float64
	}{
		{"square d=1", squareRing(), 1},
		{"square d=0.127 (real connect_pads clearance)", squareRing(), 0.127},
		{"circle d=0.2 (real thermal_gap)", CircleRing(Point{50, 50}, 0.225, 64), 0.2},
		{"rect pad d=0.127", RectRing(Point{0, 0}, 1.0, 0.6, 0), 0.127},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expanded := Expand(c.ring, c.d, 128)
			want := c.ring.CCW().AbsArea() + c.ring.Perimeter()*c.d + math.Pi*c.d*c.d
			got := expanded.AbsArea()
			// 128 segments/circle tessellation error is well under 0.1%.
			tol := want * 0.002
			if math.Abs(got-want) > tol {
				t.Errorf("Expand area = %v, want %v (Minkowski-sum identity), diff %v exceeds tol %v", got, want, got-want, tol)
			}
		})
	}
}

func TestExpandZeroOrNegativeIsNoOp(t *testing.T) {
	sq := squareRing()
	if got := Expand(sq, 0, 16); !ringEqual(got, sq) {
		t.Fatalf("Expand(d=0) should be unchanged, got %v", got)
	}
	if got := Expand(sq, -1, 16); !ringEqual(got, sq) {
		t.Fatalf("Expand(d<0) should be unchanged, got %v", got)
	}
}

func TestIsConvex(t *testing.T) {
	sq := squareRing()
	if !sq.IsConvex() {
		t.Fatal("square should be convex")
	}
	if !sq.CW().IsConvex() {
		t.Fatal("winding direction shouldn't affect convexity")
	}
	circle := CircleRing(Point{0, 0}, 5, 32)
	if !circle.IsConvex() {
		t.Fatal("regular polygon approximation of a circle should be convex")
	}
	// L-shape: a genuinely non-convex polygon (a reflex vertex).
	lShape := Ring{{0, 0}, {10, 0}, {10, 5}, {5, 5}, {5, 10}, {0, 10}}
	if lShape.IsConvex() {
		t.Fatal("L-shape should not be convex")
	}
	// Degenerate: fewer than 3 points.
	if (Ring{{0, 0}, {1, 1}}).IsConvex() {
		t.Fatal("a 2-point ring should not be reported convex")
	}
	// A single wedge from ThermalReliefHoles -- verified non-convex (its
	// inner arc curves toward the excluded interior; see IsConvex's own
	// doc comment and this package's doc.go for the full reasoning).
	holes, err := ThermalReliefHoles(Point{0, 0}, 1, 1, 0.3, 4, 45, 32)
	if err != nil {
		t.Fatalf("ThermalReliefHoles: %v", err)
	}
	if len(holes) < 2 {
		t.Fatal("expected the pad disc plus at least one spoke-gap wedge")
	}
	padDisc := holes[0]
	if !padDisc.IsConvex() {
		t.Fatal("the pad's own footprint disc should be convex (it's a plain circle)")
	}
	wedge := holes[1]
	if wedge.IsConvex() {
		t.Fatalf("a thermal spoke-gap wedge should NOT be convex (its inner arc curves the wrong way), got convex: %v", wedge)
	}
}

func TestClipConvexHoleHalfOutsideOutline(t *testing.T) {
	// Outline: 0,0 to 10,10. Clip (hole): 5,5 to 15,15 -- half in, half out.
	outline := squareRing()
	hole := Ring{{5, 5}, {15, 5}, {15, 15}, {5, 15}}
	clipped := ClipConvex(outline, hole)
	// Exact overlap is the square 5,5 to 10,10 -- area 25.
	wantArea := 25.0
	if got := clipped.AbsArea(); math.Abs(got-wantArea) > 1e-9 {
		t.Fatalf("ClipConvex area = %v, want %v", got, wantArea)
	}
}

func TestClipConvexCirclePartiallyOverlapping(t *testing.T) {
	outline := squareRing() // 0,0 - 10,10
	circle := CircleRing(Point{0, 5}, 3, 128)
	clipped := ClipConvex(outline, circle)
	got := clipped.AbsArea()
	fullArea := circle.AbsArea()
	// Circle centered exactly on the left edge: exactly half should
	// overlap the outline (x >= 0 half of the circle).
	wantArea := fullArea / 2
	tol := fullArea * 0.02
	if math.Abs(got-wantArea) > tol {
		t.Fatalf("ClipConvex(circle straddling edge) area = %v, want ~%v (half of %v)", got, wantArea, fullArea)
	}
}

func TestClipConvexFullyOutsideIsEmpty(t *testing.T) {
	outline := squareRing() // 0,0 - 10,10
	outside := Ring{{100, 100}, {110, 100}, {110, 110}, {100, 110}}
	clipped := ClipConvex(outline, outside)
	if clipped.AbsArea() > epsilon {
		t.Fatalf("ClipConvex(fully outside) area = %v, want ~0", clipped.AbsArea())
	}
}

func TestClipConvexFullyInsideReturnsHoleUnchanged(t *testing.T) {
	outline := squareRing() // 0,0 - 10,10
	inner := Ring{{2, 2}, {8, 2}, {8, 8}, {2, 8}}
	if !outline.ContainsRing(inner) {
		t.Fatal("test fixture sanity: inner should be fully contained (cross-check against ContainsRing)")
	}
	clipped := ClipConvex(outline, inner)
	wantArea := inner.AbsArea()
	if got := clipped.AbsArea(); math.Abs(got-wantArea) > 1e-9 {
		t.Fatalf("ClipConvex(fully inside) area = %v, want %v (the hole unchanged)", got, wantArea)
	}
}

func TestDistToSegment(t *testing.T) {
	a, b := Point{0, 0}, Point{10, 0}
	if got := distToSegment(Point{5, 3}, a, b); math.Abs(got-3) > 1e-9 {
		t.Fatalf("distToSegment (perpendicular) = %v, want 3", got)
	}
	if got := distToSegment(Point{15, 0}, a, b); math.Abs(got-5) > 1e-9 {
		t.Fatalf("distToSegment (past endpoint) = %v, want 5", got)
	}
}
