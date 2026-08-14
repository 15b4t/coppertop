package zonefill

import (
	"math"
	"testing"
)

func TestCircleRing(t *testing.T) {
	c := CircleRing(Point{5, 5}, 2, 64)
	if len(c) != 64 {
		t.Fatalf("len = %d, want 64", len(c))
	}
	wantArea := math.Pi * 4
	// A regular 64-gon inscribed in the circle has area (n/2)r^2 sin(2 pi/n),
	// which is necessarily a bit less than the circle itself (~0.17% for
	// n=64) -- allow that tessellation error, not a looser "eyeballed"
	// tolerance.
	if got := c.AbsArea(); math.Abs(got-wantArea)/wantArea > 0.003 {
		t.Fatalf("area = %v, want ~%v", got, wantArea)
	}
	minPt, maxPt := c.Bounds()
	if math.Abs(minPt.X-3) > 0.01 || math.Abs(maxPt.X-7) > 0.01 {
		t.Fatalf("bounds = %v..%v, want ~3..7", minPt, maxPt)
	}
}

func TestCircleRingMinSegments(t *testing.T) {
	c := CircleRing(Point{}, 1, 2) // below the minimum, should clamp up
	if len(c) < 8 {
		t.Fatalf("len = %d, want a sane minimum segment count", len(c))
	}
}

func TestRectRing(t *testing.T) {
	r := RectRing(Point{0, 0}, 4, 2, 0)
	if got := r.AbsArea(); math.Abs(got-8) > 1e-9 {
		t.Fatalf("area = %v, want 8", got)
	}
	minPt, maxPt := r.Bounds()
	if minPt != (Point{-2, -1}) || maxPt != (Point{2, 1}) {
		t.Fatalf("bounds = %v..%v", minPt, maxPt)
	}
}

func TestRectRingRotation(t *testing.T) {
	// A 4x2 rect rotated 90 degrees should have a 2x4 bounding box.
	r := RectRing(Point{0, 0}, 4, 2, 90)
	minPt, maxPt := r.Bounds()
	w, h := maxPt.X-minPt.X, maxPt.Y-minPt.Y
	if math.Abs(w-2) > 1e-6 || math.Abs(h-4) > 1e-6 {
		t.Fatalf("rotated bbox = %v x %v, want 2 x 4", w, h)
	}
	// Area must be rotation-invariant.
	if got := r.AbsArea(); math.Abs(got-8) > 1e-9 {
		t.Fatalf("area = %v, want 8", got)
	}
}

func TestRoundRectRing(t *testing.T) {
	rr := RoundRectRing(Point{0, 0}, 4, 2, 0.5, 0, 16)
	// Area of a rounded rect = rect area - 4*r^2 + pi*r^2
	// (corners are cut as squares then rounded back in with quarter circles).
	r := 0.5
	want := 4*2 - 4*r*r + math.Pi*r*r
	if got := rr.AbsArea(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("area = %v, want ~%v", got, want)
	}
}

func TestRoundRectRingDegenerateCornerIsPlainRect(t *testing.T) {
	rr := RoundRectRing(Point{0, 0}, 4, 2, 0, 0, 16)
	if got := rr.AbsArea(); math.Abs(got-8) > 1e-9 {
		t.Fatalf("area = %v, want 8 (plain rect)", got)
	}
}

func TestOvalRing(t *testing.T) {
	// A 4x2 oval: a 4x2 rect with the 2-length ends replaced by
	// semicircles of radius 1 -> area = (4-2)*2 + pi*1^2.
	ov := OvalRing(Point{0, 0}, 4, 2, 0, 32)
	want := 2*2 + math.Pi*1*1
	if got := ov.AbsArea(); math.Abs(got-want)/want > 0.01 {
		t.Fatalf("area = %v, want ~%v", got, want)
	}
}

func TestRotateAndTranslateIdentity(t *testing.T) {
	local := Ring{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	out := rotateAndTranslate(local, Point{10, 20}, 0)
	for i, p := range out {
		want := Point{local[i].X + 10, local[i].Y + 20}
		if math.Abs(p.X-want.X) > 1e-9 || math.Abs(p.Y-want.Y) > 1e-9 {
			t.Fatalf("point %d = %v, want %v", i, p, want)
		}
	}
}
