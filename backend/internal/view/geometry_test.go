package view

import (
	"math"
	"testing"
)

func TestCircumcircleQuarterArc(t *testing.T) {
	// A quarter circle of radius 10 centered at the origin: start on the
	// +x axis, end on the +y axis, mid at 45 degrees.
	s := point{10, 0}
	m := point{10 * math.Cos(math.Pi/4), 10 * math.Sin(math.Pi/4)}
	e := point{0, 10}

	center, radius, ok := circumcircle(s, m, e)
	if !ok {
		t.Fatal("circumcircle reported no solution for a valid arc")
	}
	if math.Abs(center.x) > 1e-6 || math.Abs(center.y) > 1e-6 {
		t.Errorf("center = %v, want ~(0,0)", center)
	}
	if math.Abs(radius-10) > 1e-6 {
		t.Errorf("radius = %v, want 10", radius)
	}
}

func TestCircumcircleCollinearIsNotOK(t *testing.T) {
	_, _, ok := circumcircle(point{0, 0}, point{1, 0}, point{2, 0})
	if ok {
		t.Error("circumcircle reported a solution for collinear points")
	}
}

func TestFlattenArcStaysWithinChordError(t *testing.T) {
	radius := 10.0
	s := point{radius, 0}
	m := point{radius * math.Cos(math.Pi/4), radius * math.Sin(math.Pi/4)}
	e := point{0, radius}

	pts := flattenArc(s, m, e)
	if len(pts) < 2 {
		t.Fatalf("flattenArc returned %d points, want >= 2", len(pts))
	}
	if pts[0] != s {
		t.Errorf("first point = %v, want start %v", pts[0], s)
	}
	if pts[len(pts)-1] != e {
		t.Errorf("last point = %v, want end %v", pts[len(pts)-1], e)
	}

	// Every intermediate point must sit within maxChordErrorMM of the
	// true circle (a proxy for the sagitta bound chordSteps enforces).
	for _, p := range pts {
		d := math.Hypot(p.x, p.y)
		if math.Abs(d-radius) > 1e-6 {
			t.Errorf("point %v is off the true circle: r=%v, want %v", p, d, radius)
		}
	}
	// The full quarter-circle sweep, chorded at maxChordErrorMM, must use
	// more than one segment at this radius (0.01mm error over a 10mm
	// radius quarter-turn needs a real subdivision, not a single chord).
	if len(pts) < 3 {
		t.Errorf("expected multiple chords for a 10mm-radius quarter arc, got %d points", len(pts))
	}
}

func TestFlattenArcDegenerateFallsBackToStraightLine(t *testing.T) {
	pts := flattenArc(point{0, 0}, point{1, 0}, point{2, 0})
	if len(pts) != 2 || pts[0] != (point{0, 0}) || pts[1] != (point{2, 0}) {
		t.Errorf("flattenArc(collinear) = %v, want [{0 0} {2 0}]", pts)
	}
}

func TestFlattenArcOppositeDirectionSweep(t *testing.T) {
	// mid on the OTHER side of the start-end chord from a naive shortest
	// sweep: start=(10,0), end=(-10,0), mid=(0,-10) means the arc goes the
	// "long way" clockwise through the bottom, not up through the top.
	s := point{10, 0}
	m := point{0, -10}
	e := point{-10, 0}
	pts := flattenArc(s, m, e)
	for _, p := range pts {
		if p.y > 1e-6 {
			t.Errorf("point %v has y>0, want the arc to stay in y<=0 (sweep through mid)", p)
		}
	}
}

func TestFlattenCircleClosesLoop(t *testing.T) {
	pts := flattenCircle(point{5, 5}, 3)
	if len(pts) < 4 {
		t.Fatalf("flattenCircle returned %d points, want >= 4", len(pts))
	}
	if pts[0] != pts[len(pts)-1] {
		t.Errorf("flattenCircle does not close: first %v != last %v", pts[0], pts[len(pts)-1])
	}
	for _, p := range pts {
		d := math.Hypot(p.x-5, p.y-5)
		if math.Abs(d-3) > 1e-6 {
			t.Errorf("point %v is off the circle: r=%v, want 3", p, d)
		}
	}
}

func TestChordStepsScalesWithRadius(t *testing.T) {
	small := chordSteps(1, math.Pi/2)
	large := chordSteps(1000, math.Pi/2)
	if large <= small {
		t.Errorf("chordSteps(1000, ...) = %d, want > chordSteps(1, ...) = %d", large, small)
	}
}
