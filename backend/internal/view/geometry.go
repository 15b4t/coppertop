package view

import "math"

// maxChordErrorMM is the flattening tolerance from the original Phase 1
// spec (docs/architecture/archive/phase_01.md §6.3, historical/frozen --
// CLAUDE.md): "maximum chord error of 0.01mm". Applied here, server-side,
// only to Edge.Cuts board-outline curves (see Graphics's doc comment for
// why).
const maxChordErrorMM = 0.01

// point is a local xy pair used by the arc/circle flattening helpers.
type point struct{ x, y float64 }

// circumcircle returns the center and radius of the circle passing through
// three points, as KiCad represents an arc: (start, mid, end). ok is false
// for (near-)collinear points, which have no finite circumcircle.
func circumcircle(s, m, e point) (center point, radius float64, ok bool) {
	d := 2 * (s.x*(m.y-e.y) + m.x*(e.y-s.y) + e.x*(s.y-m.y))
	if math.Abs(d) < 1e-9 {
		return point{}, 0, false
	}
	sSq := s.x*s.x + s.y*s.y
	mSq := m.x*m.x + m.y*m.y
	eSq := e.x*e.x + e.y*e.y
	ux := (sSq*(m.y-e.y) + mSq*(e.y-s.y) + eSq*(s.y-m.y)) / d
	uy := (sSq*(e.x-m.x) + mSq*(s.x-e.x) + eSq*(m.x-s.x)) / d
	center = point{ux, uy}
	radius = math.Hypot(s.x-center.x, s.y-center.y)
	return center, radius, true
}

// flattenArc returns the polyline points (including both endpoints)
// approximating the arc through start/mid/end within maxChordErrorMM,
// sweeping in the direction that actually passes through mid. Falls back
// to the straight [start, end] segment for (near-)collinear points, which
// KiCad itself only ever emits for a fully degenerate (zero-curvature) arc.
func flattenArc(start, mid, end point) []point {
	center, radius, ok := circumcircle(start, mid, end)
	if !ok || radius < 1e-9 {
		return []point{start, end}
	}

	angle := func(p point) float64 { return math.Atan2(p.y-center.y, p.x-center.x) }
	startA, midA, endA := angle(start), angle(mid), angle(end)

	// Sweep from startA to endA in whichever rotational direction passes
	// through midA (KiCad's start/mid/end triple fixes the arc's direction
	// implicitly; there are always two candidate sweeps between two angles
	// on a circle, and only one of them contains the third point).
	sweep := normalizeAngle(endA - startA)
	if !angleBetween(startA, sweep, midA) {
		sweep = sweep - math.Copysign(2*math.Pi, sweep)
	}

	steps := chordSteps(radius, sweep)
	pts := make([]point, 0, steps+1)
	for i := 0; i <= steps; i++ {
		a := startA + sweep*float64(i)/float64(steps)
		pts = append(pts, point{center.x + radius*math.Cos(a), center.y + radius*math.Sin(a)})
	}
	// Snap the endpoints back to KiCad's own coordinates exactly, rather
	// than the recomputed trig values, so the flattened polyline still
	// meets the segments on either side of it precisely.
	pts[0] = start
	pts[len(pts)-1] = end
	return pts
}

// flattenCircle returns a closed polyline (first point repeated as last)
// approximating a full circle of the given center/radius within
// maxChordErrorMM.
func flattenCircle(center point, radius float64) []point {
	if radius < 1e-9 {
		return []point{center, center}
	}
	steps := chordSteps(radius, 2*math.Pi)
	pts := make([]point, 0, steps+1)
	for i := 0; i <= steps; i++ {
		a := 2 * math.Pi * float64(i) / float64(steps)
		pts = append(pts, point{center.x + radius*math.Cos(a), center.y + radius*math.Sin(a)})
	}
	// Close the loop exactly: sin/cos(2*pi) isn't exactly sin/cos(0) in
	// float64, which would otherwise leave a sub-epsilon gap a consumer
	// like earcut treats as an open ring rather than a closed one.
	pts[len(pts)-1] = pts[0]
	return pts
}

// chordSteps returns how many equal chords a sweep of the given radius and
// signed angle (radians) needs to stay within maxChordErrorMM, i.e. the
// sagitta of each chord: e = r*(1-cos(theta/2)).
func chordSteps(radius, sweep float64) int {
	if radius <= maxChordErrorMM {
		return 1
	}
	maxTheta := 2 * math.Acos(1-maxChordErrorMM/radius)
	steps := int(math.Ceil(math.Abs(sweep) / maxTheta))
	if steps < 1 {
		steps = 1
	}
	return steps
}

// normalizeAngle wraps a radian delta into (-2*pi, 2*pi), preserving sign,
// picking the shorter of the two rotational directions as the default
// sweep (the caller flips it if that doesn't pass through mid).
func normalizeAngle(delta float64) float64 {
	for delta > math.Pi {
		delta -= 2 * math.Pi
	}
	for delta < -math.Pi {
		delta += 2 * math.Pi
	}
	return delta
}

// angleBetween reports whether angle mid lies on the arc swept from start
// by sweep radians (sweep's sign gives the direction).
func angleBetween(start, sweep, mid float64) bool {
	rel := normalizeAngle(mid - start)
	if sweep >= 0 {
		if rel < 0 {
			rel += 2 * math.Pi
		}
		return rel <= math.Abs(sweep)+1e-6
	}
	if rel > 0 {
		rel -= 2 * math.Pi
	}
	return -rel <= math.Abs(sweep)+1e-6
}
