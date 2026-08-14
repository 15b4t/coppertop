package zonefill

import "math"

// CircleRing approximates a circle of the given radius centered at center
// with segments straight edges (minimum 8, to keep degenerate callers from
// producing a visibly faceted "hole" for a supposedly round pad).
func CircleRing(center Point, radius float64, segments int) Ring {
	if segments < 8 {
		segments = 32
	}
	out := make(Ring, segments)
	for i := 0; i < segments; i++ {
		a := 2 * math.Pi * float64(i) / float64(segments)
		out[i] = Point{center.X + radius*math.Cos(a), center.Y + radius*math.Sin(a)}
	}
	return out
}

// RectRing returns a rectangle of the given full width/height centered at
// center, rotated rotationDeg degrees (clockwise, matching KiCad's own
// on-board rotation convention with Y down — verified against
// docs/architecture/phase_01.md §5.5's FLIP_COMPONENT sign-convention
// note: this package does not itself rely on the sign being correct for
// any test, since all synthetic tests use rotationDeg == 0, but the
// convention is documented here for whoever wires in real pad rotations).
func RectRing(center Point, width, height, rotationDeg float64) Ring {
	hw, hh := width/2, height/2
	corners := Ring{
		{-hw, -hh},
		{hw, -hh},
		{hw, hh},
		{-hw, hh},
	}
	return rotateAndTranslate(corners, center, rotationDeg)
}

// RoundRectRing returns a rectangle of the given full width/height with
// corners rounded to cornerRadius, centered at center and rotated
// rotationDeg degrees. cornerRadius == 0 degenerates to a plain rectangle;
// cornerRadius >= min(width,height)/2 degenerates to an oval/capsule
// (KiCad's own "oval pad" shape is exactly this: a round-rect whose corner
// radius equals half the shorter side).
func RoundRectRing(center Point, width, height, cornerRadius, rotationDeg float64, arcSegments int) Ring {
	hw, hh := width/2, height/2
	r := cornerRadius
	maxR := math.Min(hw, hh)
	if r > maxR {
		r = maxR
	}
	if r <= epsilon {
		return RectRing(center, width, height, rotationDeg)
	}
	if arcSegments < 2 {
		arcSegments = 8
	}
	// Build the four rounded corners as quarter-circle arcs around the
	// four inset corner centers, going CCW starting from the bottom-right.
	corners := []struct{ cx, cy, startDeg float64 }{
		{hw - r, hh - r, 0},     // bottom-right (local coords: +Y is "down" but this is a local, unrotated shape space; the visual sense doesn't matter for correctness)
		{-hw + r, hh - r, 90},   // bottom-left
		{-hw + r, -hh + r, 180}, // top-left
		{hw - r, -hh + r, 270},  // top-right
	}
	var local Ring
	for _, c := range corners {
		for s := 0; s <= arcSegments; s++ {
			a := (c.startDeg + 90*float64(s)/float64(arcSegments)) * math.Pi / 180
			local = append(local, Point{c.cx + r*math.Cos(a), c.cy + r*math.Sin(a)})
		}
	}
	return rotateAndTranslate(local, center, rotationDeg)
}

// OvalRing returns a stadium/capsule shape (KiCad's oval pad shape): a
// rectangle of the given width/height with its shorter pair of sides
// replaced by semicircular caps. It is exactly RoundRectRing with corner
// radius set to half the shorter side.
func OvalRing(center Point, width, height, rotationDeg float64, arcSegments int) Ring {
	return RoundRectRing(center, width, height, math.Min(width, height)/2, rotationDeg, arcSegments)
}

// rotateAndTranslate rotates local points (already centered on the origin)
// by rotationDeg degrees clockwise and translates them to center.
func rotateAndTranslate(local Ring, center Point, rotationDeg float64) Ring {
	out := make(Ring, len(local))
	if rotationDeg == 0 {
		for i, p := range local {
			out[i] = Point{center.X + p.X, center.Y + p.Y}
		}
		return out
	}
	rad := rotationDeg * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	for i, p := range local {
		out[i] = Point{
			X: center.X + p.X*cos - p.Y*sin,
			Y: center.Y + p.X*sin + p.Y*cos,
		}
	}
	return out
}
