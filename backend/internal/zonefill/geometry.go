package zonefill

import "math"

// epsilon is the tolerance used throughout this package for floating-point
// comparisons on board coordinates (millimetres). 1e-9mm is far below any
// KiCad-meaningful distance (KiCad itself formats coordinates to at most 6
// decimal places, i.e. nanometre resolution internally is 1e-6mm), so it
// only guards against binary floating-point noise, never against real
// geometric ambiguity.
const epsilon = 1e-9

// Point is a 2D point in board millimetres, Y axis down (matching the file
// format and docs/architecture/phase_01.md's "no axis flip anywhere" rule —
// this package never flips Y; callers hand it board coordinates as-is).
type Point struct {
	X, Y float64
}

// Ring is a simple, closed polygon boundary: the first point is implicitly
// connected back to the last. This package's own outputs (Expand,
// ThermalReliefHoles, Fill's Outer/Holes) are always CCW-wound
// (Area() > 0); rings passed in as input (outlines, obstacle shapes) may be
// either winding, since every function that cares normalizes internally.
type Ring []Point

// Area returns the signed polygon area via the shoelace formula: positive
// for counter-clockwise winding, negative for clockwise. Degenerate rings
// (fewer than 3 points) return 0.
func (r Ring) Area() float64 {
	n := len(r)
	if n < 3 {
		return 0
	}
	sum := 0.0
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		sum += r[i].X*r[j].Y - r[j].X*r[i].Y
	}
	return sum / 2
}

// AbsArea returns the unsigned polygon area.
func (r Ring) AbsArea() float64 {
	a := r.Area()
	if a < 0 {
		return -a
	}
	return a
}

// Perimeter returns the ring's total boundary length.
func (r Ring) Perimeter() float64 {
	n := len(r)
	if n < 2 {
		return 0
	}
	total := 0.0
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		total += math.Hypot(r[j].X-r[i].X, r[j].Y-r[i].Y)
	}
	return total
}

// Reversed returns a copy of r with point order reversed (flips winding).
func (r Ring) Reversed() Ring {
	out := make(Ring, len(r))
	for i, p := range r {
		out[len(r)-1-i] = p
	}
	return out
}

// CCW returns r wound counter-clockwise, reversing it if necessary.
func (r Ring) CCW() Ring {
	if r.Area() < 0 {
		return r.Reversed()
	}
	out := make(Ring, len(r))
	copy(out, r)
	return out
}

// CW returns r wound clockwise, reversing it if necessary.
func (r Ring) CW() Ring {
	if r.Area() > 0 {
		return r.Reversed()
	}
	out := make(Ring, len(r))
	copy(out, r)
	return out
}

// Bounds returns the axis-aligned bounding box of r as (lo, hi) corners.
func (r Ring) Bounds() (lo, hi Point) {
	if len(r) == 0 {
		return Point{}, Point{}
	}
	lo, hi = r[0], r[0]
	for _, p := range r[1:] {
		if p.X < lo.X {
			lo.X = p.X
		}
		if p.Y < lo.Y {
			lo.Y = p.Y
		}
		if p.X > hi.X {
			hi.X = p.X
		}
		if p.Y > hi.Y {
			hi.Y = p.Y
		}
	}
	return lo, hi
}

// Centroid returns the ring's area-weighted centroid (not simply the
// average of its vertices, which is biased toward densely-sampled edges).
// Degenerate (near-zero-area) rings fall back to the vertex average.
func (r Ring) Centroid() Point {
	n := len(r)
	if n == 0 {
		return Point{}
	}
	area := r.Area()
	if math.Abs(area) < epsilon {
		var sx, sy float64
		for _, p := range r {
			sx += p.X
			sy += p.Y
		}
		return Point{sx / float64(n), sy / float64(n)}
	}
	var cx, cy float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		cross := r[i].X*r[j].Y - r[j].X*r[i].Y
		cx += (r[i].X + r[j].X) * cross
		cy += (r[i].Y + r[j].Y) * cross
	}
	factor := 1 / (6 * area)
	return Point{cx * factor, cy * factor}
}

// Contains reports whether pt lies inside or on the boundary of r, using
// ray casting (even-odd rule) for the interior test plus an explicit
// boundary check. Boundary points count as contained: this keeps
// containment checks stable for obstacle shapes that are exactly tangent to
// another ring, which is common (e.g. a hole ring built with zero
// clearance sits exactly on the pad outline).
func (r Ring) Contains(pt Point) bool {
	if r.onBoundary(pt) {
		return true
	}
	return r.strictlyInside(pt)
}

// onBoundary reports whether pt lies on (within epsilon of) any edge of r.
func (r Ring) onBoundary(pt Point) bool {
	n := len(r)
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		if distToSegment(pt, r[i], r[j]) <= epsilon {
			return true
		}
	}
	return false
}

// strictlyInside implements the standard even-odd ray-casting test.
func (r Ring) strictlyInside(pt Point) bool {
	n := len(r)
	inside := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		pi, pj := r[i], r[j]
		if (pi.Y > pt.Y) != (pj.Y > pt.Y) {
			xIntersect := pi.X + (pt.Y-pi.Y)/(pj.Y-pi.Y)*(pj.X-pi.X)
			if pt.X < xIntersect {
				inside = !inside
			}
		}
	}
	return inside
}

// ContainsRing reports whether inner is fully contained within r: every
// vertex of inner lies inside-or-on r, and no edge of inner strictly
// crosses (transits from one side to the other of) any edge of r. This is
// the fast path Fill uses for the common case of an obstacle drawn
// entirely inside the pour it interacts with.
//
// Deliberately not disqualifying: an inner edge that runs exactly along
// (collinear with, overlapping) part of r's own boundary, or merely
// touches it at a single point. Both are legitimate — an obstacle's
// clearance ring is allowed to touch or even run flush along the zone
// outline (real pads do sit close to board edges) — and don't put any
// part of inner outside r, which the per-vertex Contains check above
// already guarantees. What this guards against is an inner edge that
// passes outside r *between* two vertices that individually happen to
// land inside-or-on r (possible when r is non-convex), which strict
// crossing detects and simple vertex-checking would miss.
func (r Ring) ContainsRing(inner Ring) bool {
	for _, p := range inner {
		if !r.Contains(p) {
			return false
		}
	}
	n, m := len(r), len(inner)
	for i := 0; i < n; i++ {
		a1, a2 := r[i], r[(i+1)%n]
		for j := 0; j < m; j++ {
			b1, b2 := inner[j], inner[(j+1)%m]
			if segmentsStrictlyCross(a1, a2, b1, b2) {
				return false
			}
		}
	}
	return true
}

// IntersectsRing reports whether r and other share any boundary crossing,
// or either contains the other's centroid (catches full containment either
// direction without an edge crossing).
func (r Ring) IntersectsRing(other Ring) bool {
	n, m := len(r), len(other)
	for i := 0; i < n; i++ {
		a1, a2 := r[i], r[(i+1)%n]
		for j := 0; j < m; j++ {
			b1, b2 := other[j], other[(j+1)%m]
			if segmentsProperlyIntersect(a1, a2, b1, b2) {
				return true
			}
		}
	}
	return r.Contains(other.Centroid()) || other.Contains(r.Centroid())
}

// distToSegment returns the shortest distance from pt to the segment a-b.
func distToSegment(pt, a, b Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lengthSq := dx*dx + dy*dy
	if lengthSq < epsilon*epsilon {
		return math.Hypot(pt.X-a.X, pt.Y-a.Y)
	}
	t := ((pt.X-a.X)*dx + (pt.Y-a.Y)*dy) / lengthSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	projX, projY := a.X+t*dx, a.Y+t*dy
	return math.Hypot(pt.X-projX, pt.Y-projY)
}

// orientation returns the sign of the cross product (b-a) x (c-a): positive
// for a counter-clockwise turn, negative for clockwise, zero for collinear.
func orientation(a, b, c Point) float64 {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}

// segmentsStrictlyCross reports whether segment p1-p2 transversally
// crosses segment p3-p4 — each segment has an endpoint strictly on each
// side of the other's line. Unlike segmentsProperlyIntersect, a collinear
// overlap (of any length, including a single shared endpoint) never
// counts here: touching or running flush along another segment is not a
// transversal crossing. See ContainsRing for why that distinction matters.
func segmentsStrictlyCross(p1, p2, p3, p4 Point) bool {
	d1 := orientation(p3, p4, p1)
	d2 := orientation(p3, p4, p2)
	d3 := orientation(p1, p2, p3)
	d4 := orientation(p1, p2, p4)
	return ((d1 > epsilon && d2 < -epsilon) || (d1 < -epsilon && d2 > epsilon)) &&
		((d3 > epsilon && d4 < -epsilon) || (d3 < -epsilon && d4 > epsilon))
}

// segmentsProperlyIntersect reports whether segment p1-p2 crosses segment
// p3-p4 at a point that is not merely a shared endpoint. Collinear overlaps
// of positive length are also reported as intersecting — appropriate for
// IntersectsRing's "is there any real interaction" use, where two shapes
// sharing a flush edge should count as touching. ContainsRing does NOT use
// this: see segmentsStrictlyCross and ContainsRing's own doc comment for
// why containment needs the stricter, transversal-only notion instead.
func segmentsProperlyIntersect(p1, p2, p3, p4 Point) bool {
	d1 := orientation(p3, p4, p1)
	d2 := orientation(p3, p4, p2)
	d3 := orientation(p1, p2, p3)
	d4 := orientation(p1, p2, p4)

	if ((d1 > epsilon && d2 < -epsilon) || (d1 < -epsilon && d2 > epsilon)) &&
		((d3 > epsilon && d4 < -epsilon) || (d3 < -epsilon && d4 > epsilon)) {
		return true
	}
	// Collinear cases: two segments that merely touch at one shared
	// endpoint (e.g. two polygon edges radiating from a common vertex in
	// different directions, or — the case that actually surfaced this —
	// two rays from the same point in *exactly opposite* directions,
	// which are collinear by construction, not near-collinear by
	// accident) are not an intersection. Only report true if the
	// collinear segments actually overlap along a positive length, not
	// just at a point.
	if math.Abs(d1) <= epsilon && math.Abs(d2) <= epsilon &&
		math.Abs(d3) <= epsilon && math.Abs(d4) <= epsilon {
		return collinearOverlapLength(p1, p2, p3, p4) > epsilon
	}
	return false
}

// collinearOverlapLength returns the length of the overlap between two
// (assumed collinear or near-collinear) segments p1-p2 and p3-p4, by
// projecting p3 and p4 onto p1-p2's own parametrization and intersecting
// the resulting interval with [0,1]. Returns 0 for segments that only
// touch at a single point, or don't overlap at all.
func collinearOverlapLength(p1, p2, p3, p4 Point) float64 {
	dir := Point{p2.X - p1.X, p2.Y - p1.Y}
	lenSq := dir.X*dir.X + dir.Y*dir.Y
	if lenSq < epsilon*epsilon {
		return 0
	}
	length := math.Sqrt(lenSq)
	proj := func(p Point) float64 {
		return ((p.X-p1.X)*dir.X + (p.Y-p1.Y)*dir.Y) / lenSq
	}
	t3, t4 := proj(p3), proj(p4)
	if t3 > t4 {
		t3, t4 = t4, t3
	}
	lo := math.Max(0, t3)
	hi := math.Min(1, t4)
	if hi <= lo {
		return 0
	}
	return (hi - lo) * length
}

// IsConvex reports whether r is a convex simple polygon: walking its
// vertices in order, every turn (the cross product of consecutive edge
// vectors) has the same sign, allowing collinear points (a zero cross
// product, within epsilon) anywhere. A ring with fewer than 3 points, or
// one whose every turn is collinear (degenerate, zero-area), is reported as
// not convex.
//
// This is the test Fill uses to decide whether a boundary-straddling
// obstacle hole can be clipped exactly (ClipConvex, valid only for a convex
// clip polygon) or must fall back to the conservative skip-and-warn path.
// Every hole shape this package's own shapes.go/Expand produce for a plain
// clearance ring or a thermal pad disc is convex; ThermalReliefHoles'
// annulus-sector spoke-gap wedges are the one shape this package builds
// that is generally NOT convex — verified directly (not assumed): a wedge
// bounded by two concentric arcs and two radial edges has its inner
// (pad-radius) arc curving toward the excluded interior, so the chord
// between two non-adjacent points on that arc passes outside the wedge,
// which flips the turn sign at the arc-to-radial-edge junctions for any
// wedge tessellated with more than one segment on the inner arc (the
// common case for any non-trivial spoke angle). IsConvex is a general
// per-ring test, not special-cased to any particular caller's shape.
func (r Ring) IsConvex() bool {
	n := len(r)
	if n < 3 {
		return false
	}
	sign := 0.0
	for i := 0; i < n; i++ {
		a := r[i]
		b := r[(i+1)%n]
		c := r[(i+2)%n]
		cross := orientation(a, b, c)
		if math.Abs(cross) <= epsilon {
			continue // collinear turn: doesn't disqualify convexity either way.
		}
		turn := 1.0
		if cross < 0 {
			turn = -1.0
		}
		switch {
		case sign == 0:
			sign = turn
		case sign != turn:
			return false
		}
	}
	return sign != 0
}

// ClipConvex returns subject ∩ convexClip via Sutherland–Hodgman polygon
// clipping: subject is clipped successively against each edge of
// convexClip, each edge treated as an infinite half-plane boundary (interior
// to the left, matching this package's CCW-is-interior-on-the-left
// convention — see Expand's own doc comment). convexClip is normalized to
// CCW internally, so callers don't need to pre-wind it.
//
// subject may be ANY simple polygon, convex or not (this package's zone
// outlines usually aren't) — Sutherland–Hodgman only requires the *clip*
// polygon to be convex, which is exactly the case IsConvex exists to
// establish before calling this. Only the exact overlap is returned, never
// an approximation.
//
// Returns nil if subject and convexClip don't overlap, or if either input
// has fewer than 3 points. Callers must not assume the result has any
// particular minimum point count — check AbsArea() > 0 before treating it
// as a real hole, exactly like any other Ring this package produces.
func ClipConvex(subject, convexClip Ring) Ring {
	if len(subject) < 3 || len(convexClip) < 3 {
		return nil
	}
	clip := convexClip.CCW()
	output := subject
	n := len(clip)
	for i := 0; i < n && len(output) > 0; i++ {
		edgeA, edgeB := clip[i], clip[(i+1)%n]
		input := output
		output = nil
		m := len(input)
		for j := 0; j < m; j++ {
			cur := input[j]
			prev := input[(j-1+m)%m]
			curInside := orientation(edgeA, edgeB, cur) >= -epsilon
			prevInside := orientation(edgeA, edgeB, prev) >= -epsilon
			switch {
			case curInside && prevInside:
				output = append(output, cur)
			case curInside && !prevInside:
				output = append(output, lineIntersect(prev, cur, edgeA, edgeB), cur)
			case !curInside && prevInside:
				output = append(output, lineIntersect(prev, cur, edgeA, edgeB))
			default:
				// Both outside this edge's half-plane: contributes nothing.
			}
		}
	}
	return output
}

// lineIntersect returns the intersection point of the infinite line through
// p1-p2 with the infinite line through a-b, using the standard two-point
// line-intersection formula. Callers (ClipConvex) only ever invoke this
// when the two segments are already known to straddle the line (one
// endpoint inside, one outside its half-plane), so the lines are
// guaranteed non-parallel in every real call; the parallel fallback below
// only guards against floating-point degeneracy at that boundary.
func lineIntersect(p1, p2, a, b Point) Point {
	x1, y1 := p1.X, p1.Y
	x2, y2 := p2.X, p2.Y
	x3, y3 := a.X, a.Y
	x4, y4 := b.X, b.Y
	denom := (x1-x2)*(y3-y4) - (y1-y2)*(x3-x4)
	if math.Abs(denom) < epsilon {
		return p2
	}
	pre := x1*y2 - y1*x2
	post := x3*y4 - y3*x4
	return Point{
		X: (pre*(x3-x4) - (x1-x2)*post) / denom,
		Y: (pre*(y3-y4) - (y1-y2)*post) / denom,
	}
}

// Expand returns r offset outward by distance d — a Minkowski sum with a
// disc of radius d, using round joins: each edge is translated outward
// along its outward normal, and consecutive offset edges are joined by a
// circular arc (approximated by up to arcSegments segments per full circle)
// centered on the original vertex.
//
// This is exact for convex input (every shape this package builds via
// shapes.go is convex), which is what makes the closed-form Minkowski-sum
// area identity Area(Expand(r,d)) == r.AbsArea() + r.Perimeter()*d + πd²
// hold — see geometry_test.go, which checks Expand against that formula
// directly rather than against approximate/eyeballed coordinates.
// Non-convex input at a reflex vertex can produce self-intersecting output;
// this package never calls Expand on non-convex rings.
//
// d <= 0 returns a copy of r unchanged (no shrink support: this package
// never shrinks a pour boundary itself, only expands obstacle exclusions —
// see the package doc for why).
func Expand(r Ring, d float64, arcSegments int) Ring {
	n := len(r)
	if n < 3 || d <= 0 {
		out := make(Ring, n)
		copy(out, r)
		return out
	}
	r = r.CCW()
	if arcSegments < 3 {
		arcSegments = 16
	}

	normals := make([]Point, n)
	for i := 0; i < n; i++ {
		p, q := r[i], r[(i+1)%n]
		dx, dy := q.X-p.X, q.Y-p.Y
		length := math.Hypot(dx, dy)
		if length < epsilon {
			normals[i] = Point{0, 0}
			continue
		}
		// Outward normal for a CCW polygon: rotate the edge direction by
		// -90 degrees (interior is to the left of a CCW edge, so outward
		// is to the right).
		normals[i] = Point{dy / length, -dx / length}
	}

	out := make(Ring, 0, n*(arcSegments/2+2))
	for i := 0; i < n; i++ {
		p, q := r[i], r[(i+1)%n]
		nrm := normals[i]
		out = append(out, Point{p.X + nrm.X*d, p.Y + nrm.Y*d})
		out = append(out, Point{q.X + nrm.X*d, q.Y + nrm.Y*d})

		nextN := normals[(i+1)%n]
		a1 := math.Atan2(nrm.Y, nrm.X)
		a2 := math.Atan2(nextN.Y, nextN.X)
		for a2 < a1 {
			a2 += 2 * math.Pi
		}
		sweep := a2 - a1
		if sweep > epsilon && sweep < 2*math.Pi-epsilon {
			steps := int(math.Ceil(sweep / (2 * math.Pi) * float64(arcSegments)))
			if steps < 1 {
				steps = 1
			}
			for s := 1; s < steps; s++ {
				a := a1 + sweep*float64(s)/float64(steps)
				out = append(out, Point{q.X + math.Cos(a)*d, q.Y + math.Sin(a)*d})
			}
		}
	}
	return out
}
