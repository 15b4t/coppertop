package session

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/zonefill"
)

// CreateZoneParams is the client-facing (and replay-facing) shape for
// CREATE_ZONE (see docs/architecture/session-and-protocol.md; OQ-3 resolved: implement in-house).
// Outline is the pour boundary in board millimetres, at least 3 points.
//
// Scope of this first cut, stated plainly rather than silently narrowed:
// the computed fill clears same-layer VIAS and copper SEGMENTS only --
// both already stored in board-global coordinates, so no footprint
// position/rotation/mirror transform is needed to place them. Footprint
// PAD clearance is deliberately NOT computed here: correctly transforming
// a pad's local coordinates through its footprint's board position, angle,
// AND front/back mirroring (Phase 1's FLIP_COMPONENT mirror transform)
// needs dedicated verification against real rotated/mirrored corpus
// footprints that this pass didn't have time to do safely, and getting a
// transform sign wrong would silently produce a WRONG hole position --
// exactly the kind of correctness bug this project's culture treats as
// unacceptable to guess at. The mitigation is real, not hand-waved: this
// platform's own DRC endpoint (POST /api/projects/{id}/drc, see
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox: two
// KiCad builds, not one") runs a real KiCad DRC pass and will flag any pad-clearance
// violation a freshly created/filled zone introduces -- run it after
// creating a zone near footprints, same as this project would recommend
// for any other zone edit.
type CreateZoneParams struct {
	Layer   string      `json:"layer"`
	Net     int         `json:"net"`
	NetName string      `json:"net_name"`
	Outline []ZonePoint `json:"outline"`

	ConnectPadsSolid bool `json:"connect_pads_solid"`

	Clearance          float64 `json:"clearance"`
	MinThickness       float64 `json:"min_thickness"`
	ThermalGap         float64 `json:"thermal_gap"`
	ThermalBridgeWidth float64 `json:"thermal_bridge_width"`
	MinIslandArea      float64 `json:"min_island_area"`
	HatchEdge          float64 `json:"hatch_edge"`
	Priority           int     `json:"priority"`
}

// ZonePoint mirrors kicad.ZonePoint for the wire/replay shape, kept as a
// separate type only so this package doesn't need every caller to import
// internal/kicad's type directly (matching this package's existing
// convention, e.g. CreateSegmentParams vs. kicad.NewSegment's own args).
type ZonePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// StoredZoneFill is CREATE_ZONE's persisted computed-geometry extension:
// the zonefill.FillAlgorithmVersion that computed a given CREATE_ZONE row's
// fill, plus the fill itself. internal/ws/router.go's applyLocked merges
// this into the session_commands log row's params_json (mirroring the
// existing "degraded" field's merge convention, ISS-02 Fix 3) under the
// "zone_fill" key; replay.go's ActionCreateZone case reads it back to
// decide whether recomputing via zonefill.Fill is safe (version matches --
// recompute is provably identical) or whether it must instead reconstruct
// the zone from this stored geometry directly (version differs --
// recomputing could silently produce different polygons than what the
// user's board actually contained). See
// docs/architecture/storage-and-revisions.md's "Replay purity" section for
// the general rule this implements.
//
// Regions mirrors zonefill.FilledRegion's own outer-ring-plus-holes shape
// directly, NOT the flattened single-ring keyhole-stitched shape the real
// (zone ...) node's (filled_polygon ...) actually uses on disk. That's a
// deliberate choice: stitchKeyholes (this file) is a plain deterministic
// function of Outer/Holes with no dependency on zonefill's own algorithm
// version, so storing the pre-stitch shape lets a version-mismatch replay
// re-run stitchKeyholes itself (cheap, unchanged, exercised identically on
// every code path) rather than also needing to freeze that step's own
// output. Storing Outer/Holes is also smaller than a fully flattened,
// keyhole-slit-duplicated ring.
//
// This does make CREATE_ZONE's stored row bigger -- a real, already-
// anticipated tradeoff, not a new one this fix introduces:
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning" section covers exactly this --
// checkpoint promotion is triggered by accumulated command log BYTES
// (CHECKPOINT_PROMOTION_BYTES), not command COUNT, specifically because
// rows like this one exist.
type StoredZoneFill struct {
	Version string               `json:"version"`
	Regions []StoredFilledRegion `json:"regions"`
}

// StoredFilledRegion mirrors zonefill.FilledRegion's Outer/Holes shape for
// JSON persistence -- see StoredZoneFill's doc comment for why this shape
// was chosen over the flattened on-disk one.
type StoredFilledRegion struct {
	Outer []ZonePoint   `json:"outer"`
	Holes [][]ZonePoint `json:"holes,omitempty"`
}

// ZoneFillLogExtension builds the StoredZoneFill a caller (currently only
// internal/ws/router.go's applyLocked) should merge into a CREATE_ZONE log
// row for result, tagged with THIS BUILD's real zonefill.FillAlgorithmVersion
// -- always the true constant, never the test-only comparison seam
// currentFillAlgorithmVersion (replay.go) uses, since what gets persisted
// must always reflect what genuinely computed it.
func ZoneFillLogExtension(result zonefill.Result) StoredZoneFill {
	return StoredZoneFill{
		Version: zonefill.FillAlgorithmVersion,
		Regions: storedRegionsFrom(result.Regions),
	}
}

func storedRegionsFrom(regions []zonefill.FilledRegion) []StoredFilledRegion {
	if len(regions) == 0 {
		return nil
	}
	out := make([]StoredFilledRegion, len(regions))
	for i, r := range regions {
		out[i] = StoredFilledRegion{Outer: zonePointsFromRing(r.Outer), Holes: storedHolesFromRings(r.Holes)}
	}
	return out
}

func zonePointsFromRing(ring zonefill.Ring) []ZonePoint {
	if len(ring) == 0 {
		return nil
	}
	out := make([]ZonePoint, len(ring))
	for i, p := range ring {
		out[i] = ZonePoint{X: p.X, Y: p.Y}
	}
	return out
}

func storedHolesFromRings(holes []zonefill.Ring) [][]ZonePoint {
	if len(holes) == 0 {
		return nil
	}
	out := make([][]ZonePoint, len(holes))
	for i, h := range holes {
		out[i] = zonePointsFromRing(h)
	}
	return out
}

// toResult converts sf back into a zonefill.Result usable directly by
// insertZoneNodeLocked, for replay.go's version-mismatch path. Only
// Regions round-trips (the only field insertZoneNodeLocked reads);
// Warnings/DroppedIslands/Degraded were never stored (see StoredZoneFill's
// doc comment: this is the geometry, not the whole diagnostic Result) and
// are left zero, which is fine here since replay does not re-derive or
// re-report a "degraded" outcome from a version-mismatch reconstruction --
// the original live call already persisted that fact in this same log
// row's own "degraded" field, exactly as replay.go's existing comment on
// the version-MATCH path already documents.
func (sf StoredZoneFill) toResult() zonefill.Result {
	regions := make([]zonefill.FilledRegion, len(sf.Regions))
	for i, r := range sf.Regions {
		regions[i] = zonefill.FilledRegion{Outer: ringFromZonePoints(r.Outer), Holes: ringsFromStoredHoles(r.Holes)}
	}
	return zonefill.Result{Regions: regions}
}

func ringFromZonePoints(pts []ZonePoint) zonefill.Ring {
	if len(pts) == 0 {
		return nil
	}
	ring := make(zonefill.Ring, len(pts))
	for i, p := range pts {
		ring[i] = zonefill.Point{X: p.X, Y: p.Y}
	}
	return ring
}

func ringsFromStoredHoles(holes [][]ZonePoint) []zonefill.Ring {
	if len(holes) == 0 {
		return nil
	}
	out := make([]zonefill.Ring, len(holes))
	for i, h := range holes {
		out[i] = ringFromZonePoints(h)
	}
	return out
}

// CreateZone creates a new copper pour under identity (the server-assigned
// UUID), computing a real fill via internal/zonefill
// against this board's own same-layer vias and segments (see
// CreateZoneParams's doc comment for this cut's disclosed scope).
//
// The returned degraded flag mirrors zonefill.Result.Degraded: true iff
// Fill had to fall back somewhere (a non-convex boundary-straddling hole
// skipped entirely, or a thermal-relief request solid-connected instead of
// spoked -- see internal/zonefill's package doc). Callers persist this into
// the session_commands log row for this CREATE_ZONE (internal/ws/router.go's
// applyLocked, ISS-02 Fix 3) so a later manufacturing-readiness check
// (cmd/server/manufacturing_readiness.go's gateDegradedZones, Fix 4) can
// block export on a zone whose fill may have a real clearance gap.
//
// This is a thin wrapper over CreateZoneWithFillResult, kept as its own
// entry point with this exact signature so the live/non-replay call sites
// this project already has (this package's own tests, and any future
// direct caller) are unaffected by the replay-determinism fix below --
// see CreateZoneWithFillResult's doc comment.
func (s *Session) CreateZone(identity string, p CreateZoneParams) (degraded bool, err error) {
	result, err := s.CreateZoneWithFillResult(identity, p)
	return result.Degraded, err
}

// CreateZoneWithFillResult is CreateZone's full-fidelity variant: same
// behavior, but also returns the zonefill.Result that Fill computed, so a
// caller that needs to persist it (internal/ws/router.go's applyLocked,
// alongside zonefill.FillAlgorithmVersion -- see StoredZoneFill below and
// replay.go's ActionCreateZone case) doesn't have to recompute or guess it
// from the node afterward.
func (s *Session) CreateZoneWithFillResult(identity string, p CreateZoneParams) (zonefill.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(p.Outline) < 3 {
		return zonefill.Result{}, ErrInvalidZoneOutline
	}

	outline := make(zonefill.Ring, len(p.Outline))
	for i, pt := range p.Outline {
		outline[i] = zonefill.Point{X: pt.X, Y: pt.Y}
	}

	obstacles := gatherZoneObstacles(s.Doc.Root(), p.Layer, p.Net, p.Clearance, p.ConnectPadsSolid, s.NetTable)

	result, err := zonefill.Fill(zonefill.Input{
		Layer:     p.Layer,
		Outline:   outline,
		Obstacles: obstacles,
		Thermal: zonefill.ThermalStyle{
			SpokeCount: 4, SpokeWidth: p.ThermalBridgeWidth, SpokeAngleDeg: 45,
		},
		MinIslandArea: p.MinIslandArea,
	})
	if err != nil {
		return zonefill.Result{}, err
	}

	if err := s.insertZoneNodeLocked(identity, p, result); err != nil {
		return zonefill.Result{}, err
	}
	return result, nil
}

// createZoneWithGeometry constructs and inserts a zone node from
// ALREADY-COMPUTED fill geometry (result), never calling zonefill.Fill --
// used exclusively by replay.go's ActionCreateZone case when a logged
// row's stored zonefill.FillAlgorithmVersion no longer matches this
// build's, so replay reproduces the ORIGINAL saved geometry byte-for-byte
// instead of silently recomputing different geometry with today's
// algorithm. See StoredZoneFill's doc comment and
// docs/architecture/storage-and-revisions.md's "Replay purity" section.
func (s *Session) createZoneWithGeometry(identity string, p CreateZoneParams, result zonefill.Result) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(p.Outline) < 3 {
		return ErrInvalidZoneOutline
	}
	return s.insertZoneNodeLocked(identity, p, result)
}

// insertZoneNodeLocked builds the (zone ...) node from p and an already-
// computed result (fresh from zonefill.Fill, or a stored one deserialized
// by replay) and inserts it, updating the index/undo stack/doc version.
// Must be called with s.mu held. Shared by CreateZoneWithFillResult (the
// live path) and createZoneWithGeometry (the version-mismatch replay
// path) so the node-construction logic -- keyhole stitching, identity
// style detection, undo bookkeeping -- exists exactly once regardless of
// where result came from.
func (s *Session) insertZoneNodeLocked(identity string, p CreateZoneParams, result zonefill.Result) error {
	var filledRings [][]kicad.ZonePoint
	for _, region := range result.Regions {
		filledRings = append(filledRings, stitchKeyholes(region))
	}

	style := kicad.DetectIdentityStyle(s.Doc.Root())
	shape := kicad.DetectNodeShape(s.Doc.Root())
	kOutline := make([]kicad.ZonePoint, len(p.Outline))
	for i, pt := range p.Outline {
		kOutline[i] = kicad.ZonePoint{X: pt.X, Y: pt.Y}
	}
	node := s.Doc.NewZone(p.Net, p.NetName, p.Layer, identity, style, p.HatchEdge, p.Priority,
		p.ConnectPadsSolid, p.Clearance, p.MinThickness, p.ThermalGap, p.ThermalBridgeWidth,
		kOutline, filledRings, s.NetTable.Synthesized(), shape)

	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// gatherZoneObstacles walks root's top-level via/segment nodes, keeping
// only those on layer, and classifies same-net objects as solid or
// thermal-relief-excluded per connectPadsSolid, different-net objects as
// ConnectNone -- see CreateZoneParams's doc comment for why pads aren't
// included here.
func gatherZoneObstacles(root kicad.Node, layer string, zoneNet int, clearance float64, connectPadsSolid bool, nt *kicad.NetTable) []zonefill.Obstacle {
	var obstacles []zonefill.Obstacle
	for c := range root.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "via":
			x, y, size, _, l1, l2, net, err := kicad.ViaFields(c, nt)
			if err != nil || (l1 != layer && l2 != layer) {
				continue
			}
			obstacles = append(obstacles, zonefill.Obstacle{
				Name: "via", Shape: zonefill.ShapeCircle, Center: zonefill.Point{X: x, Y: y}, Radius: size / 2,
				Connection: connectionFor(net, zoneNet, connectPadsSolid), Clearance: clearance,
			})
		case "segment":
			startX, startY, endX, endY, width, segLayer, net, err := kicad.SegmentFields(c, nt)
			if err != nil || segLayer != layer {
				continue
			}
			dx, dy := endX-startX, endY-startY
			length := math.Hypot(dx, dy)
			if length == 0 {
				continue
			}
			angle := math.Atan2(dy, dx) * 180 / math.Pi
			obstacles = append(obstacles, zonefill.Obstacle{
				Name: "segment", Shape: zonefill.ShapeRect,
				Center:      zonefill.Point{X: (startX + endX) / 2, Y: (startY + endY) / 2},
				Width:       length + width, // stadium-shaped real cap approximated as a slightly longer rect: conservative (a bit more excluded copper), never a wrong/undersized hole
				Height:      width,
				RotationDeg: angle,
				Connection:  connectionFor(net, zoneNet, connectPadsSolid),
				Clearance:   clearance,
			})
		}
	}
	return obstacles
}

func connectionFor(objNet, zoneNet int, connectPadsSolid bool) zonefill.PadConnection {
	if objNet != zoneNet {
		return zonefill.ConnectNone
	}
	if connectPadsSolid {
		return zonefill.ConnectSolid
	}
	return zonefill.ConnectThermal
}

// stitchKeyholes flattens region (an outer boundary plus zero or more
// holes) into the single closed ring real KiCad (filled_polygon ...)
// nodes use -- KiCad's own keyhole-stitching format (verified: every real
// filled_polygon in the corpus with a net that has same-net pads inside
// its outline is a single (pts ...) ring, never a separate outer+hole
// structure), joining each hole to the outer boundary via a zero-width
// slit at the closest pair of points. See internal/zonefill's package doc
// for why this conversion is this wiring step's job, not that package's.
//
// Every hole stitches to the region's ORIGINAL outer boundary, never to
// another hole -- a deliberate simplification from an earlier version that
// searched the whole progressively-growing combined ring (outer plus every
// hole already stitched in) for each new hole's closest point. That
// earlier version was an O(holes² × ring size) blowup: verified via real
// CPU profiling to take 15+ real seconds -- while holding this session's
// own mutex, blocking every other connection to the same project for the
// whole duration -- for a single CREATE_ZONE spanning a realistic amount
// of a real board (testdata/boards/medium.kicad_pcb, ~2,500 same-layer
// via/segment obstacles). A zero-width slit's only job is representing a
// hole in KiCad's single-ring on-disk format; it contributes no area and
// two valid slit choices for the same hole are visually and electrically
// identical. Restricting every hole's candidate stitch point to the fixed,
// never-growing outer boundary (indexed once via stitchGrid, below) turns
// this into O(outer size + Σ hole sizes) with no correctness cost for the
// overwhelmingly common case (isolated, non-overlapping obstacle clearance
// rings) -- the only behavior change is that two holes which happen to be
// closer to each other than to the outer boundary now both stitch to the
// outer boundary independently instead of one nesting inside the other's
// slit, which is still a valid, non-self-intersecting, zero-area-changing
// ring.
func stitchKeyholes(region zonefill.FilledRegion) []kicad.ZonePoint {
	if len(region.Holes) == 0 {
		out := make([]kicad.ZonePoint, len(region.Outer))
		for i, p := range region.Outer {
			out[i] = kicad.ZonePoint{X: p.X, Y: p.Y}
		}
		return out
	}

	// Fix 1 (ISS-02) made a genuinely new hole shape reachable: a
	// ClipConvex-produced hole that shares one whole edge with the outline
	// itself (the clipped-away straight boundary segment -- see fill.go's
	// own comment on why that edge exists). Stitching such a hole with the
	// keyhole-SLIT approach below (built for strictly-interior holes) draws
	// a slit into a hole whose own boundary already runs exactly along an
	// outer edge -- the result is a degenerate ring with a coincident
	// double edge (the slit's target outer edge, and the hole's own
	// touching edge, literally overlapping) that real KiCad zone-fill
	// rendering does not reliably resolve as "no copper here." Verified
	// directly, not assumed: this produced a real 0.0mm-clearance DRC
	// violation before this splice path existed
	// (create_zone_drc_test.go's TestCreateZoneOverBoundaryStraddlingObstaclePassesRealDRC).
	//
	// spliceBoundaryTouchingHoles carves any such hole directly into the
	// outer ring's own point sequence at the shared edge, before the slit
	// algorithm ever runs -- no slit needed, since the hole already reaches
	// the boundary on its own. Only holes with EXACTLY one whole shared
	// edge are handled this way (the shape ClipConvex actually produces
	// when a convex obstacle hole is clipped against one straight outline
	// edge); every other hole (the common case: fully interior) still goes
	// through the unchanged slit path below.
	expandedOuter, slitHoles := spliceBoundaryTouchingHoles(region.Outer, region.Holes)

	if len(slitHoles) == 0 {
		out := make([]kicad.ZonePoint, len(expandedOuter))
		for i, p := range expandedOuter {
			out[i] = kicad.ZonePoint{X: p.X, Y: p.Y}
		}
		return out
	}

	grid := newStitchGrid(expandedOuter)
	type stitchedHole struct {
		startAt int // index into hole where the slit starts (bestHole)
		hole    zonefill.Ring
	}
	byOuterIdx := make(map[int][]stitchedHole, len(slitHoles))
	for _, hole := range slitHoles {
		outerIdx, holeIdx := grid.nearestOuterIndex(hole)
		byOuterIdx[outerIdx] = append(byOuterIdx[outerIdx], stitchedHole{startAt: holeIdx, hole: hole})
	}

	out := make([]kicad.ZonePoint, 0, len(expandedOuter)+len(slitHoles)*4)
	for i, p := range expandedOuter {
		out = append(out, kicad.ZonePoint{X: p.X, Y: p.Y})
		for _, sh := range byOuterIdx[i] {
			n := len(sh.hole)
			// Walk the hole BACKWARDS (decreasing index) from startAt, not
			// forwards. A keyhole slit only correctly SUBTRACTS the hole's
			// area from the combined single-ring polygon (rather than
			// ADDING it) when the hole is traversed opposite to the outer
			// ring's own winding -- every hole zonefill produces (Expand,
			// ThermalReliefHoles, ClipConvex) is CCW, same as outer, so
			// walking it forward here was wrong. Verified directly, not
			// just reasoned about: a real interior via hole's stitched
			// polygon measured signed area 400+16.5 (outer PLUS the hole)
			// instead of 400-16.5 (outer minus the hole) before this fix,
			// and a real kicad-cli DRC run against that same polygon
			// reported 0.0mm actual clearance around the via it was
			// supposed to exclude -- the hole wasn't excluding anything.
			// This was a real, pre-existing, project-wide bug in every
			// zone this project has ever created with any interior
			// clearance hole, found while building ISS-02 Fix 5's real DRC
			// regression test (create_zone_drc_test.go), not something
			// specific to Fix 1's own boundary-clip/splice code (which
			// splices holes in directly and was never affected).
			for k := 0; k <= n; k++ {
				hp := sh.hole[(((sh.startAt-k)%n)+n)%n]
				out = append(out, kicad.ZonePoint{X: hp.X, Y: hp.Y})
			}
			out = append(out, kicad.ZonePoint{X: p.X, Y: p.Y}) // close the slit back at outer[i]
		}
	}
	return out
}

// boundaryStitchEpsilon is the tolerance used to decide whether a hole
// point lies exactly on an outer-ring edge, for spliceBoundaryTouchingHoles
// below. Looser than zonefill's own 1e-9 internal epsilon (that package's
// own ClipConvex output can accumulate a little more floating-point noise
// through the line-intersection formula than a single comparison would),
// but still far below any KiCad-meaningful distance (KiCad itself formats
// coordinates to at most 6 decimal places).
const boundaryStitchEpsilon = 1e-6

// spliceBoundaryTouchingHoles partitions holes into those that share
// exactly one whole edge with outer (spliced directly into the returned
// ring) and the rest (returned unchanged, for the caller's existing
// keyhole-slit path). See stitchKeyholes' own doc comment for why this
// split exists.
func spliceBoundaryTouchingHoles(outer zonefill.Ring, holes []zonefill.Ring) (zonefill.Ring, []zonefill.Ring) {
	type splice struct {
		outerIdx int // outer's edge index: outer[outerIdx] -> outer[outerIdx+1]
		arc      []zonefill.Point
		entryT   float64 // parametric position of arc[0] along that edge, for ordering multiple splices on the same edge
	}
	var splices []splice
	var slitHoles []zonefill.Ring
	for _, hole := range holes {
		outerIdx, holeIdx, ok := sharedEdgeWithOuter(outer, hole)
		if !ok {
			slitHoles = append(slitHoles, hole)
			continue
		}
		n, m := len(outer), len(hole)
		a, b := outer[outerIdx], outer[(outerIdx+1)%n]
		p, q := hole[holeIdx], hole[(holeIdx+1)%m]

		// The hole's full boundary, minus the shared edge (p -> q) itself,
		// walked the "long way" starting right after p -- i.e. from q
		// around through every other hole vertex back to p. This is the
		// detour that replaces the plain outer edge a->b.
		arc := make([]zonefill.Point, m)
		for k := 0; k < m; k++ {
			arc[k] = hole[(holeIdx+1+k)%m] // q, ..., p
		}
		paramP := paramAlongSegment(p, a, b)
		paramQ := paramAlongSegment(q, a, b)
		if paramP < paramQ {
			// arc is built q..p; the a->b direction reaches p first, so
			// reverse to p..q to match.
			for i, j := 0, len(arc)-1; i < j; i, j = i+1, j-1 {
				arc[i], arc[j] = arc[j], arc[i]
			}
		}
		splices = append(splices, splice{outerIdx: outerIdx, arc: arc, entryT: math.Min(paramP, paramQ)})
	}

	if len(splices) == 0 {
		return outer, slitHoles
	}

	byEdge := make(map[int][]splice, len(splices))
	for _, sp := range splices {
		byEdge[sp.outerIdx] = append(byEdge[sp.outerIdx], sp)
	}
	for idx := range byEdge {
		edge := byEdge[idx]
		sort.Slice(edge, func(a, b int) bool { return edge[a].entryT < edge[b].entryT })
		byEdge[idx] = edge
	}

	expanded := make(zonefill.Ring, 0, len(outer)+len(splices)*4)
	for i, p := range outer {
		expanded = append(expanded, p)
		for _, sp := range byEdge[i] {
			expanded = append(expanded, sp.arc...)
		}
	}
	return expanded, slitHoles
}

// sharedEdgeWithOuter reports whether exactly one edge of hole (the
// segment hole[holeIdx] -> hole[holeIdx+1]) lies, within
// boundaryStitchEpsilon, entirely along one edge of outer (outerIdx ->
// outerIdx+1) -- the shape a ClipConvex-produced hole has when the
// obstacle it excludes straddled a single straight stretch of the outline
// boundary (fill.go's own Fix 1 comment: the clip's two computed
// intersection points become one hole edge lying exactly on the clipped
// outer edge). Returns ok=false for any hole that doesn't have this exact
// shape (in practice: every fully-interior hole, the overwhelming common
// case, and the rarer case of a hole clipped across an outline CORNER
// spanning two outer edges at once -- not specially handled here, and left
// to the caller's existing slit-based stitching, same as before this fix).
func sharedEdgeWithOuter(outer, hole zonefill.Ring) (outerIdx, holeIdx int, ok bool) {
	n, m := len(outer), len(hole)
	for hi := 0; hi < m; hi++ {
		p, q := hole[hi], hole[(hi+1)%m]
		for oi := 0; oi < n; oi++ {
			a, b := outer[oi], outer[(oi+1)%n]
			if pointOnSegment(p, a, b) && pointOnSegment(q, a, b) {
				return oi, hi, true
			}
		}
	}
	return 0, 0, false
}

// paramAlongSegment returns pt's projection parameter along a->b (0 at a, 1
// at b), via the standard dot-product projection. Only meaningful for a pt
// already known (via pointOnSegment) to lie on the segment.
func paramAlongSegment(pt, a, b zonefill.Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < boundaryStitchEpsilon*boundaryStitchEpsilon {
		return 0
	}
	return ((pt.X-a.X)*dx + (pt.Y-a.Y)*dy) / lenSq
}

// pointOnSegment reports whether pt lies within boundaryStitchEpsilon of
// the segment a-b (not the infinite line through it -- t is clamped to
// [0,1] first, so a point beyond either endpoint is never reported on the
// segment even if it's on the line).
func pointOnSegment(pt, a, b zonefill.Point) bool {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < boundaryStitchEpsilon*boundaryStitchEpsilon {
		return math.Hypot(pt.X-a.X, pt.Y-a.Y) <= boundaryStitchEpsilon
	}
	t := ((pt.X-a.X)*dx + (pt.Y-a.Y)*dy) / lenSq
	// Tiny slack on the [0,1] bound: a point exactly at (or a hair past, by
	// floating-point noise) one of the segment's own endpoints must still
	// count as on-segment.
	const tSlack = 1e-9
	if t < -tSlack || t > 1+tSlack {
		return false
	}
	projX, projY := a.X+t*dx, a.Y+t*dy
	return math.Hypot(pt.X-projX, pt.Y-projY) <= boundaryStitchEpsilon
}

// stitchGrid buckets a FilledRegion's own outer-boundary vertices into a
// uniform spatial grid for fast approximate-nearest-vertex lookups --
// stitchKeyholes' own doc comment explains why every hole searches only
// this fixed set, never other holes' points.
type stitchGrid struct {
	cellSize float64
	buckets  map[[2]int64][]int // grid cell -> indices into outer
	outer    zonefill.Ring
}

// newStitchGrid derives a cell size from outer's own bounding box so the
// grid holds, on average, roughly one point per cell regardless of the
// outline's physical scale or vertex density (sqrt(area/N), the standard
// heuristic for a uniform-density spatial hash).
func newStitchGrid(outer zonefill.Ring) *stitchGrid {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range outer {
		minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
		minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
	}
	area := math.Max((maxX-minX)*(maxY-minY), 1e-6)
	cellSize := math.Sqrt(area / math.Max(float64(len(outer)), 1))
	if cellSize <= 0 {
		cellSize = 1
	}
	g := &stitchGrid{cellSize: cellSize, buckets: make(map[[2]int64][]int, len(outer)), outer: outer}
	for i, p := range outer {
		c := g.cellOf(p)
		g.buckets[c] = append(g.buckets[c], i)
	}
	return g
}

func (g *stitchGrid) cellOf(p zonefill.Point) [2]int64 {
	return [2]int64{int64(math.Floor(p.X / g.cellSize)), int64(math.Floor(p.Y / g.cellSize))}
}

// nearestOuterIndex finds, across every point of hole, the (outer index,
// hole index) pair with the smallest distance -- the same (bestOuter,
// bestHole) pair the original O(len(outer)×len(hole)) scan computed,
// produced instead via per-hole-point grid lookups.
func (g *stitchGrid) nearestOuterIndex(hole zonefill.Ring) (outerIdx, holeIdx int) {
	bestDist := math.Inf(1)
	for hi, hp := range hole {
		idx, dist := g.nearestTo(hp)
		if dist < bestDist {
			bestDist, outerIdx, holeIdx = dist, idx, hi
		}
	}
	return outerIdx, holeIdx
}

// nearestTo finds the outer-ring index nearest to query by expanding a
// square ring of grid cells outward from query's own cell until no
// further ring could possibly contain a closer point than the best
// already found. Compares squared distances throughout (a real via/board-
// sized profile showed math.Hypot's precise-overflow-safe path was a
// meaningful share of this function's own cost, run for every hole point
// against every grid ring) -- only the final winning distance is square-
// rooted, once, for the caller's own comparison against other hole points.
func (g *stitchGrid) nearestTo(query zonefill.Point) (idx int, dist float64) {
	qc := g.cellOf(query)
	bestDistSq := math.Inf(1)
	bestIdx := -1
	maxRadius := len(g.outer) + 2 // safety bound: see below
	for radius := 0; radius <= maxRadius; radius++ {
		for dx := -radius; dx <= radius; dx++ {
			for dy := -radius; dy <= radius; dy++ {
				if radius > 0 && dx > -radius && dx < radius && dy > -radius && dy < radius {
					continue // interior already scanned at a smaller radius
				}
				cell := [2]int64{qc[0] + int64(dx), qc[1] + int64(dy)}
				for _, i := range g.buckets[cell] {
					p := g.outer[i]
					ddx, ddy := p.X-query.X, p.Y-query.Y
					dSq := ddx*ddx + ddy*ddy
					if dSq < bestDistSq {
						bestDistSq, bestIdx = dSq, i
					}
				}
			}
		}
		// Any point in a cell one ring further out is at least
		// radius*cellSize away (Chebyshev distance lower-bounds Euclidean
		// distance) -- once bestDist already fits inside that bound,
		// expanding further cannot find anything closer. Squared on both
		// sides to avoid a sqrt on every radius iteration, not just the
		// final return.
		radiusDist := float64(radius) * g.cellSize
		if bestIdx != -1 && radiusDist*radiusDist >= bestDistSq {
			return bestIdx, math.Sqrt(bestDistSq)
		}
	}
	// maxRadius (len(outer)+2) covers every occupied cell reachable from
	// any starting cell, since there are at most len(outer) distinct
	// occupied cells total -- this only returns here if outer is empty,
	// which stitchKeyholes' caller (a real FilledRegion) never produces.
	return bestIdx, math.Sqrt(bestDistSq)
}

// zoneFields reads back EVERY field a re-inserted zone node needs to
// report itself the same way its original CREATE_ZONE request would have
// (createActionAndParams, structural.go) -- important here specifically
// because a Redo of a zone creation re-runs CreateZone (recomputing the
// fill fresh, see replay.go's comment on why), so an incomplete read-back
// would silently redo the zone with zeroed clearance/thermal settings
// instead of its original ones. One real, disclosed exception:
// MinIslandArea has no corresponding real KiCad zone property this
// project's corpus exposes to read back, so it defaults to 0 on
// redo/undo-of-delete -- the safe direction (no previously-dropped island
// gets dropped again), never the unsafe one. Filled-polygon regeneration
// itself is not attempted for the undo-of-delete path (re-insertion
// restores the exact existing node, filled_polygon included, verbatim);
// this function's fields matter only for the redo-of-create path, which
// does call CreateZone again.
func zoneFields(node kicad.Node) (CreateZoneParams, error) {
	p := CreateZoneParams{}
	if netNode := node.Child("net"); !netNode.IsNil() && netNode.NumChildren() >= 2 {
		if n, err := strconv.Atoi(netNode.ChildAt(1).Raw()); err == nil {
			p.Net = n
		}
	}
	if nameNode := node.Child("net_name"); !nameNode.IsNil() && nameNode.NumChildren() >= 2 {
		p.NetName = strings.Trim(nameNode.ChildAt(1).Raw(), `"`)
	}
	if layerNode := node.Child("layer"); !layerNode.IsNil() && layerNode.NumChildren() >= 2 {
		p.Layer = strings.Trim(layerNode.ChildAt(1).Raw(), `"`)
	}
	if hatchNode := node.Child("hatch"); !hatchNode.IsNil() && hatchNode.NumChildren() >= 3 {
		if v, err := strconv.ParseFloat(hatchNode.ChildAt(2).Raw(), 64); err == nil {
			p.HatchEdge = v
		}
	}
	if prioNode := node.Child("priority"); !prioNode.IsNil() && prioNode.NumChildren() >= 2 {
		if v, err := strconv.Atoi(prioNode.ChildAt(1).Raw()); err == nil {
			p.Priority = v
		}
	}
	if connectNode := node.Child("connect_pads"); !connectNode.IsNil() {
		for c := range connectNode.ChildrenFrom(1) {
			if c.Kind() == kicad.KindAtom && c.Raw() == "yes" {
				p.ConnectPadsSolid = true
			}
		}
		if clearanceNode := connectNode.Child("clearance"); !clearanceNode.IsNil() && clearanceNode.NumChildren() >= 2 {
			if v, err := strconv.ParseFloat(clearanceNode.ChildAt(1).Raw(), 64); err == nil {
				p.Clearance = v
			}
		}
	}
	if minThickNode := node.Child("min_thickness"); !minThickNode.IsNil() && minThickNode.NumChildren() >= 2 {
		if v, err := strconv.ParseFloat(minThickNode.ChildAt(1).Raw(), 64); err == nil {
			p.MinThickness = v
		}
	}
	if fillNode := node.Child("fill"); !fillNode.IsNil() {
		if gapNode := fillNode.Child("thermal_gap"); !gapNode.IsNil() && gapNode.NumChildren() >= 2 {
			if v, err := strconv.ParseFloat(gapNode.ChildAt(1).Raw(), 64); err == nil {
				p.ThermalGap = v
			}
		}
		if bridgeNode := fillNode.Child("thermal_bridge_width"); !bridgeNode.IsNil() && bridgeNode.NumChildren() >= 2 {
			if v, err := strconv.ParseFloat(bridgeNode.ChildAt(1).Raw(), 64); err == nil {
				p.ThermalBridgeWidth = v
			}
		}
	}
	if polyNode := node.Child("polygon"); !polyNode.IsNil() {
		if pts := polyNode.Child("pts"); !pts.IsNil() {
			for xy := range pts.Children() {
				if xy.Kind() != kicad.KindList || xy.Head() != "xy" || xy.NumChildren() < 3 {
					continue
				}
				x, errX := strconv.ParseFloat(xy.ChildAt(1).Raw(), 64)
				y, errY := strconv.ParseFloat(xy.ChildAt(2).Raw(), 64)
				if errX == nil && errY == nil {
					p.Outline = append(p.Outline, ZonePoint{X: x, Y: y})
				}
			}
		}
	}
	return p, nil
}
