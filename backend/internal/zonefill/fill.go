package zonefill

import "fmt"

// PadConnection mirrors KiCad's own per-object zone connection style
// (verified against real (connect_pads ...) nodes in
// testdata/boards/medium.kicad_pcb: "yes" = solid, absent/"no" = thermal
// relief; a per-object zone_connect override on the pad itself can further
// override the zone's default — resolving that precedence from a real AST
// is the wiring step's job, not this package's; callers hand Fill the
// already-resolved Connection for each Obstacle).
type PadConnection int

const (
	// ConnectThermal excludes the obstacle with thermal-relief spokes
	// (only supported for ShapeCircle/ShapeOval obstacles — see
	// ThermalReliefHoles and the package doc's disclosed gaps).
	ConnectThermal PadConnection = iota
	// ConnectSolid excludes the obstacle with a plain clearance ring and
	// no spokes — the normal treatment for same-net pads/vias with
	// connect_pads "yes".
	ConnectSolid
	// ConnectNone excludes the obstacle with a plain clearance ring and
	// no spokes, for objects that are never electrically connected to
	// this pour (different net, or a higher-priority different-net
	// zone). Geometrically identical to ConnectSolid; kept distinct so
	// callers can express *why* an object is excluded, which matters to
	// the follow-up wiring step even though it doesn't change this
	// package's output.
	ConnectNone
)

// ShapeKind selects which shapes.go constructor an Obstacle's geometry
// comes from.
type ShapeKind int

const (
	// ShapeCircle uses Obstacle.Center/Radius.
	ShapeCircle ShapeKind = iota
	// ShapeRect uses Obstacle.Center/Width/Height/RotationDeg.
	ShapeRect
	// ShapeRoundRect uses ShapeRect's fields plus Obstacle.CornerRadius.
	ShapeRoundRect
	// ShapeOval uses the same fields as ShapeRect (CornerRadius is
	// derived automatically as half the shorter side).
	ShapeOval
	// ShapePolygon uses Obstacle.Polygon verbatim (already positioned in
	// board coordinates) — for custom pad shapes or another zone's real
	// outline.
	ShapePolygon
)

// Obstacle is one copper object (pad, track segment, via, or
// higher-priority zone) the pour must clear on the same layer. Geometry
// fields are interpreted by Shape: Center/Radius for ShapeCircle;
// Center/Width/Height/RotationDeg for ShapeRect; those plus CornerRadius
// for ShapeRoundRect/ShapeOval; Polygon (already in board coordinates) for
// ShapePolygon.
type Obstacle struct {
	// Name is an optional diagnostic label (e.g. "R14 pad 1"), surfaced in
	// warnings and error messages. Not required to be unique.
	Name string

	Shape        ShapeKind
	Center       Point
	Radius       float64
	Width        float64
	Height       float64
	CornerRadius float64
	RotationDeg  float64
	Polygon      Ring

	// Connection selects the exclusion style — see PadConnection.
	Connection PadConnection

	// Clearance is the effective exclusion distance for this obstacle:
	// for ConnectNone/ConnectSolid, the plain clearance ring's offset;
	// for ConnectThermal, the thermal_gap distance (the annulus width
	// before spokes are cut through it).
	Clearance float64
}

// ThermalStyle carries the zone's own spoke geometry, applied to every
// ConnectThermal obstacle (a per-obstacle override, e.g. a wider spoke for
// one specific via, is out of this package's scope — real KiCad zones
// don't expose that either; thermal_bridge_width/thermal_gap are zone-wide
// settings, verified against every (fill ...) node in
// testdata/boards/medium.kicad_pcb).
type ThermalStyle struct {
	SpokeCount    int
	SpokeWidth    float64
	SpokeAngleDeg float64
}

// Input is everything Fill needs to compute one layer's worth of one
// zone's fill.
type Input struct {
	Layer     string
	Outline   Ring
	Obstacles []Obstacle
	Thermal   ThermalStyle

	// MinIslandArea is the minimum area (mm²) an electrically-isolated
	// fragment of the pour must have to survive; smaller fragments are
	// dropped. Mirrors KiCad's own zone "Minimum island area" property.
	MinIslandArea float64

	// ArcSegments controls tessellation quality for circle/oval/round-
	// rect expansion and thermal wedge arcs. 0 uses each function's own
	// default.
	ArcSegments int

	// RasterResolution overrides the grid cell size used for island
	// connectivity analysis (see islands.go). 0 auto-derives it from the
	// outline's size. Exposed mainly for tests that need a coarser/finer
	// grid than the auto default.
	RasterResolution float64
}

// FilledRegion is one contiguous filled area: an outer boundary and zero
// or more holes cut out of it for clearance/thermal-relief exclusions.
// This is a standard "polygon with holes" representation (exterior ring +
// interior rings) — a different, but equivalent and more directly usable,
// representation than KiCad's own on-disk (filled_polygon ...) format,
// which flattens holes into a single ring per fragment via keyhole
// stitching. Producing that on-disk format from a FilledRegion is the
// wiring step's job, not this package's — see the package doc.
type FilledRegion struct {
	Outer Ring
	Holes []Ring
}

// Result is Fill's output for one layer of one zone.
type Result struct {
	Layer   string
	Regions []FilledRegion

	// DroppedIslands counts electrically-isolated fragments that were
	// computed and then discarded for falling below MinIslandArea.
	DroppedIslands int

	// Warnings records obstacles this package could not precisely exclude
	// at all (a non-convex hole straddling the outline boundary — rare,
	// see the package doc) or thermal-relief requests it fell back on
	// (non-circular shape solid-connected instead, or a circular
	// obstacle too small for the configured spoke count). Fill never
	// fails outright for these; it degrades conservatively and reports
	// why. A convex hole straddling the boundary is now clipped exactly
	// (see ClipConvex) and does NOT add a warning — that path is no
	// longer a degraded outcome, just ordinary precise geometry.
	Warnings []string

	// Degraded is true iff Warnings is non-empty: a real, disclosed
	// precision or connectivity compromise was made somewhere in this
	// fill (as opposed to Warnings simply being unset because nothing
	// unusual happened). Callers that persist or gate on fill quality
	// (see internal/session.CreateZone and cmd/server's manufacturing
	// readiness gates) should use this rather than re-deriving it.
	Degraded bool
}

// Fill computes the filled copper geometry for one zone on one layer: the
// outline minus every obstacle's clearance/thermal-relief exclusion, with
// sub-MinIslandArea fragments removed.
func Fill(in Input) (Result, error) {
	if len(in.Outline) < 3 {
		return Result{}, fmt.Errorf("zonefill: outline needs at least 3 points, got %d", len(in.Outline))
	}
	outer := in.Outline.CCW()
	arcSeg := in.ArcSegments
	if arcSeg <= 0 {
		// 32 (was 16 before ISS-02 Fix 5's real-DRC investigation): a
		// boundary-clipped convex hole's clip-line endpoints land exactly
		// on the outline edge (fill.go's own boundary-clip branch, Fix 1)
		// and everything else is a tessellated arc -- at 16 segments/circle,
		// a real kicad-cli DRC run against a via positioned at exactly the
		// theoretical minimum clearance measured ~0.0014mm LESS than the
		// intended offset (a real, verified chord-sagitta shortfall, not
		// tessellation in the abstract: create_zone_drc_test.go's
		// TestCreateZoneOverBoundaryStraddlingObstaclePassesRealDRC
		// reproduced this directly). 32 segments/circle cuts that sagitta
		// error roughly 4x, closing it in that exact real-DRC test, for a
		// cheap doubling of vertex count on what's usually a small circle
		// (a via or pad) -- not the zone outline itself, which this
		// function never re-tessellates.
		arcSeg = 32
	}

	var holes []Ring
	var warnings []string
	for _, obs := range in.Obstacles {
		obsHoles, warn, err := obstacleHoles(obs, in.Thermal, arcSeg)
		if err != nil {
			name := obs.Name
			if name == "" {
				name = "<unnamed>"
			}
			return Result{}, fmt.Errorf("zonefill: obstacle %q: %w", name, err)
		}
		if warn != "" {
			warnings = append(warnings, warn)
		}
		for _, h := range obsHoles {
			if h.AbsArea() < epsilon {
				continue
			}
			switch {
			case outer.ContainsRing(h):
				holes = append(holes, h)
			case outer.IntersectsRing(h):
				name := obs.Name
				if name == "" {
					name = "<unnamed>"
				}
				if h.IsConvex() {
					// The common case: a plain clearance ring or a thermal
					// pad disc straddling the outline boundary. Every hole
					// shape this package builds other than a thermal
					// spoke-gap wedge is convex (see IsConvex's own doc
					// comment), so Sutherland-Hodgman gives the EXACT
					// in-bounds portion — not an approximation — and this
					// is no longer a degraded outcome worth warning about.
					clipped := ClipConvex(outer, h)
					if clipped.AbsArea() > epsilon {
						holes = append(holes, clipped)
					}
					// Else: after exact clipping there's no real overlap
					// left (e.g. the two shapes only touched at a single
					// point/edge) -- nothing to exclude.
				} else {
					// Last-resort conservative path: a non-convex hole
					// (only a ThermalReliefHoles spoke-gap wedge can be
					// non-convex — see IsConvex) straddling the outline
					// boundary. Sutherland-Hodgman requires a convex clip
					// polygon, so exact clipping isn't available here; skip
					// the exclusion entirely rather than risk an incorrect
					// clip (conservative: extra copper, never a wrong
					// hole). This should be rare in practice: it only hits
					// when a thermal spoke's own gap wedge -- not the pad
					// disc itself, which is always convex -- straddles the
					// zone's own outline boundary, an exotic combination.
					warnings = append(warnings, fmt.Sprintf(
						"obstacle %q thermal spoke-gap exclusion is not fully contained in the outline and is not convex; skipped as a last-resort conservative fallback (extra copper, never a wrong hole) -- this is rare and not the general answer for boundary-straddling holes", name))
				}
			default:
				// Fully outside the outline: no interaction.
			}
		}
	}

	regions, dropped := splitIntoRegions(outer, holes, in.MinIslandArea, in.RasterResolution)
	return Result{
		Layer:          in.Layer,
		Regions:        regions,
		DroppedIslands: dropped,
		Warnings:       warnings,
		Degraded:       len(warnings) > 0,
	}, nil
}

// obstacleHoles builds the hole ring(s) for one obstacle, dispatching on
// Shape for the base (unexpanded) geometry and on Connection for the
// exclusion style.
func obstacleHoles(obs Obstacle, thermal ThermalStyle, arcSeg int) ([]Ring, string, error) {
	base, err := obstacleBaseRing(obs, arcSeg)
	if err != nil {
		return nil, "", err
	}

	if obs.Connection != ConnectThermal {
		return []Ring{Expand(base, obs.Clearance, arcSeg)}, "", nil
	}

	radius := obs.Radius
	switch obs.Shape {
	case ShapeCircle:
		// radius already set.
	case ShapeOval, ShapeRoundRect:
		radius = maxOf(obs.Width, obs.Height) / 2
	default:
		name := obs.Name
		if name == "" {
			name = "<unnamed>"
		}
		// Real rect/round-rect thermal spokes aren't modeled (see the
		// package doc's disclosed gaps). The old fallback here (a plain
		// clearance ring with no spokes) was wrong in the dangerous
		// direction: it isolated the pad from the pour it was supposed to
		// connect to, the opposite of what ConnectThermal means. No hole
		// at all -- the pad's own footprint IS the pour at that point --
		// is solid-connected instead: manufacturable, and electrically
		// correct where an open circuit is not.
		warn := fmt.Sprintf("obstacle %q requested thermal relief on a non-circular/oval shape; solid-connected instead (no clearance hole) since spoke geometry isn't modeled for this shape", name)
		return nil, warn, nil
	}
	holes, err := ThermalReliefHoles(obs.Center, radius, obs.Clearance, thermal.SpokeWidth, thermal.SpokeCount, thermal.SpokeAngleDeg+obs.RotationDeg, arcSeg)
	if err != nil {
		// A real, frequently-hit case, not a hypothetical: a via/pad small
		// enough that the zone's own configured spoke count/width simply
		// cannot fit around its radius without the spokes overlapping each
		// other (ThermalReliefHoles' own doc comment) -- verified against a
		// real board (testdata/boards/medium.kicad_pcb's own 0.45mm-size
		// vias, common on any dense/HDI-style design) with this package's
		// default UI settings (thermal_bridge_width 0.4mm): every same-net
		// zone drawn over one of those vias hit this error and, before this
		// fallback existed, aborted the ENTIRE zone -- not just that one
		// via's own exclusion -- turning "draw a copper pour" into an
		// unconditional failure on any board using small vias, regardless
		// of outline size or which other obstacles were involved. Matching
		// this function's own established convention for the other
		// disclosed thermal-relief gap two paragraphs up (non-circular
		// shape requesting thermal relief): degrade to a plain solid
		// clearance ring for just this one obstacle and warn, rather than
		// letting one obstacle's geometry veto the whole pour.
		name := obs.Name
		if name == "" {
			name = "<unnamed>"
		}
		warn := fmt.Sprintf("obstacle %q: %v; falling back to a plain clearance ring (no spokes)", name, err)
		return []Ring{Expand(base, obs.Clearance, arcSeg)}, warn, nil
	}
	return holes, "", nil
}

func obstacleBaseRing(obs Obstacle, arcSeg int) (Ring, error) {
	switch obs.Shape {
	case ShapeCircle:
		if obs.Radius <= 0 {
			return nil, fmt.Errorf("circle obstacle needs Radius > 0, got %g", obs.Radius)
		}
		return CircleRing(obs.Center, obs.Radius, arcSeg*2), nil
	case ShapeRect:
		if obs.Width <= 0 || obs.Height <= 0 {
			return nil, fmt.Errorf("rect obstacle needs Width and Height > 0, got %g x %g", obs.Width, obs.Height)
		}
		return RectRing(obs.Center, obs.Width, obs.Height, obs.RotationDeg), nil
	case ShapeRoundRect:
		if obs.Width <= 0 || obs.Height <= 0 {
			return nil, fmt.Errorf("round-rect obstacle needs Width and Height > 0, got %g x %g", obs.Width, obs.Height)
		}
		return RoundRectRing(obs.Center, obs.Width, obs.Height, obs.CornerRadius, obs.RotationDeg, arcSeg), nil
	case ShapeOval:
		if obs.Width <= 0 || obs.Height <= 0 {
			return nil, fmt.Errorf("oval obstacle needs Width and Height > 0, got %g x %g", obs.Width, obs.Height)
		}
		return OvalRing(obs.Center, obs.Width, obs.Height, obs.RotationDeg, arcSeg), nil
	case ShapePolygon:
		if len(obs.Polygon) < 3 {
			return nil, fmt.Errorf("polygon obstacle needs at least 3 points, got %d", len(obs.Polygon))
		}
		return obs.Polygon, nil
	default:
		return nil, fmt.Errorf("unknown obstacle shape kind %d", obs.Shape)
	}
}

func maxOf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
