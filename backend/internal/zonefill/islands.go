package zonefill

import "math"

// maxRasterCells bounds the grid used by splitIntoRegions so a pathological
// (very large outline / very fine resolution) input degrades resolution
// rather than allocating unbounded memory.
const maxRasterCells = 4_000_000

// splitIntoRegions decides, for a single outer boundary and its collected
// holes, whether the fill is one connected piece (the overwhelmingly common
// case) or has been pinched into two or more disconnected pieces by
// overlapping/adjacent holes, and drops any piece whose area is below
// minArea.
//
// Exact vector polygon splitting (general subject-minus-many-convex-holes,
// producing however many disjoint output contours the holes' union
// happens to carve) is a real, harder problem than this package solves
// exactly — see the package doc's disclosed-gaps section. Instead,
// connectivity is resolved with a bounded raster flood-fill: the outline's
// bounding box is sampled on a grid at `resolution` (auto-derived from the
// geometry if resolution <= 0, clamped so the grid never exceeds
// maxRasterCells cells), each cell classified filled/excluded by the exact
// vector Contains tests already used elsewhere in this package, and
// 4-connected components are extracted by BFS.
//
// This raster step is *only* used to answer the connectivity question and
// to measure each piece's area against minArea — it never touches the
// common, non-split case: when there is exactly one component (or zero),
// the caller's original vector Outer ring and full Holes list are returned
// completely unmodified, with zero raster-induced precision loss. Only
// when a real split is detected does this package fall back to
// reconstructing each surviving piece's boundary from the raster via
// traceContour + simplify — an approximation of that piece's true vector
// shape, bounded by `resolution`, disclosed rather than presented as exact.
func splitIntoRegions(outer Ring, holes []Ring, minArea, resolution float64) ([]FilledRegion, int) {
	if len(holes) == 0 {
		return []FilledRegion{{Outer: outer, Holes: nil}}, 0
	}

	minB, maxB := outer.Bounds()
	w, h := maxB.X-minB.X, maxB.Y-minB.Y
	if w <= 0 || h <= 0 {
		return []FilledRegion{{Outer: outer, Holes: holes}}, 0
	}

	if resolution <= 0 {
		resolution = defaultRasterResolution(w, h)
	}
	cols := int(math.Ceil(w/resolution)) + 1
	rows := int(math.Ceil(h/resolution)) + 1
	for cols*rows > maxRasterCells {
		resolution *= 1.5
		cols = int(math.Ceil(w/resolution)) + 1
		rows = int(math.Ceil(h/resolution)) + 1
	}

	// Two passes rather than one combined "for each cell, for each hole"
	// loop: an earlier version tested every hole against every cell in the
	// WHOLE grid, which is correct but was verified (via real CPU
	// profiling against testdata/boards/medium.kicad_pcb's own ~2,500
	// same-layer via/segment obstacles) to cost several real seconds --
	// cols*rows*holes point-in-polygon tests, when the overwhelming
	// majority of (cell, hole) pairs are nowhere near each other (a via's
	// clearance-circle hole only ever affects a handful of cells around
	// its own small bounding box, not the whole board). Restricting each
	// hole's exclusion pass to its own local bounding box in raster-cell
	// coordinates turns this into cols*rows (outer containment, cheap: a
	// handful of vertices) plus Σ(hole's own cell count × hole's own
	// vertex count) (exclusion) -- proportional to how much area holes
	// actually occupy, not to the whole grid times every hole.
	filled := make([]bool, cols*rows)
	for row := 0; row < rows; row++ {
		y := minB.Y + (float64(row)+0.5)*resolution
		for col := 0; col < cols; col++ {
			x := minB.X + (float64(col)+0.5)*resolution
			pt := Point{X: x, Y: y}
			if outer.strictlyInside(pt) || outer.onBoundary(pt) {
				filled[row*cols+col] = true
			}
		}
	}
	for _, hole := range holes {
		hMinB, hMaxB := hole.Bounds()
		colStart := clampInt(int(math.Floor((hMinB.X-minB.X)/resolution)), 0, cols-1)
		colEnd := clampInt(int(math.Ceil((hMaxB.X-minB.X)/resolution)), 0, cols-1)
		rowStart := clampInt(int(math.Floor((hMinB.Y-minB.Y)/resolution)), 0, rows-1)
		rowEnd := clampInt(int(math.Ceil((hMaxB.Y-minB.Y)/resolution)), 0, rows-1)
		for row := rowStart; row <= rowEnd; row++ {
			y := minB.Y + (float64(row)+0.5)*resolution
			base := row * cols
			for col := colStart; col <= colEnd; col++ {
				if !filled[base+col] {
					continue // already outside outer or excluded by an earlier hole
				}
				x := minB.X + (float64(col)+0.5)*resolution
				if hole.strictlyInside(Point{X: x, Y: y}) {
					filled[base+col] = false
				}
			}
		}
	}

	components := connectedComponents(filled, cols, rows)
	cellArea := resolution * resolution

	// minNoiseFloorCells drops a component before it's ever measured
	// against minArea or traced into a boundary: a handful of isolated
	// raster cells (verified real case: a component reduced to exactly 1
	// cell, area == cellArea, next to a hole clipped right against the
	// outline boundary -- Fix 1, ISS-02, made this reachable for the first
	// time against a real corpus zone, testdata/boards/medium.kicad_pcb's
	// VCC-DDR/F.Cu zone) is grid-discretization noise, not a real
	// electrically-isolated fragment -- traceContour+simplifyRing cannot
	// meaningfully reconstruct a polygon from that few cells at all (the
	// boundary would be as coarse as the grid itself). This is a distinct
	// concept from minArea (a real, user-facing "smallest island worth
	// keeping" setting, which can legitimately be 0 to keep every real
	// island) and is never counted in the returned dropped count, which
	// documents only minArea-based drops.
	const minNoiseFloorCells = 4

	if len(components) <= 1 {
		if len(components) == 1 {
			if len(components[0]) < minNoiseFloorCells {
				return nil, 0
			}
			if float64(len(components[0]))*cellArea < minArea {
				return nil, 1
			}
		}
		// Single piece (or the whole grid came up empty, e.g. holes cover
		// the entire outline): the exact original vector shape is
		// correct as-is, no raster reconstruction needed.
		return []FilledRegion{{Outer: outer, Holes: holes}}, 0
	}

	var regions []FilledRegion
	dropped := 0
	for _, cells := range components {
		if len(cells) < minNoiseFloorCells {
			continue
		}
		area := float64(len(cells)) * cellArea
		if area < minArea {
			dropped++
			continue
		}
		boundary := traceContour(cells, cols, rows, minB, resolution)
		if len(boundary) < 3 {
			dropped++
			continue
		}
		boundary = simplifyRing(boundary, resolution*1.5)
		regions = append(regions, FilledRegion{
			Outer: boundary,
			Holes: holesWithin(boundary, holes),
		})
	}
	return regions, dropped
}

// clampInt restricts v to [lo, hi] -- used to keep a hole's own raster-cell
// bounding box (splitIntoRegions) inside the grid it's a local restriction
// of, since a hole can legitimately extend beyond the outer boundary's own
// bounding box (e.g. a via straddling the outline's edge).
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// defaultRasterResolution picks a grid cell size fine enough to resolve
// features at roughly 1/200th of the outline's smaller dimension, which is
// comfortably finer than any realistic clearance/thermal-gap value (tenths
// of a millimetre) on boards sized in tens of millimetres, while staying
// well under maxRasterCells.
func defaultRasterResolution(w, h float64) float64 {
	smaller := math.Min(w, h)
	res := smaller / 200
	if res <= 0 {
		res = math.Max(w, h) / 200
	}
	if res <= 0 {
		res = 0.01
	}
	return res
}

// connectedComponents runs a 4-connectivity BFS over the filled grid and
// returns, for each component, the list of flat cell indices it contains.
func connectedComponents(filled []bool, cols, rows int) [][]int {
	visited := make([]bool, len(filled))
	var components [][]int
	for start := 0; start < len(filled); start++ {
		if !filled[start] || visited[start] {
			continue
		}
		visited[start] = true
		queue := []int{start}
		cells := []int{start}
		for len(queue) > 0 {
			cur := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			r, c := cur/cols, cur%cols
			for _, nb := range neighbors4(r, c, cols, rows) {
				if filled[nb] && !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
					cells = append(cells, nb)
				}
			}
		}
		components = append(components, cells)
	}
	return components
}

func neighbors4(r, c, cols, rows int) []int {
	var out []int
	if r > 0 {
		out = append(out, (r-1)*cols+c)
	}
	if r < rows-1 {
		out = append(out, (r+1)*cols+c)
	}
	if c > 0 {
		out = append(out, r*cols+c-1)
	}
	if c < cols-1 {
		out = append(out, r*cols+c+1)
	}
	return out
}

// traceContour extracts the outer boundary of a set of filled grid cells as
// a polygon in board coordinates, using the standard "boundary edges of a
// binary raster region" method: a unit grid edge between two cells (or
// between a cell and the grid's outside) is a boundary edge exactly when
// one side is filled and the other is not. Boundary edges are walked into
// closed loops; the loop enclosing the largest area is returned as the
// outer boundary (a component can have inner loops too, if the holes that
// carved it happen to leave a fully-enclosed excluded pocket inside it —
// those are already tracked precisely as vector Holes via holesWithin, so
// only the single outermost loop is needed here).
func traceContour(cells []int, cols, rows int, origin Point, resolution float64) Ring {
	filledSet := make(map[int]bool, len(cells))
	for _, c := range cells {
		filledSet[c] = true
	}
	isFilled := func(r, c int) bool {
		if r < 0 || r >= rows || c < 0 || c >= cols {
			return false
		}
		return filledSet[r*cols+c]
	}

	type edge struct{ a, b [2]int } // grid-corner coordinates (col,row)
	var edges []edge
	for _, idx := range cells {
		r, c := idx/cols, idx%cols
		// Cell (r,c) occupies corners (c,r)-(c+1,r)-(c+1,r+1)-(c,r+1).
		if !isFilled(r-1, c) { // top edge exposed
			edges = append(edges, edge{[2]int{c, r}, [2]int{c + 1, r}})
		}
		if !isFilled(r+1, c) { // bottom edge exposed
			edges = append(edges, edge{[2]int{c, r + 1}, [2]int{c + 1, r + 1}})
		}
		if !isFilled(r, c-1) { // left edge exposed
			edges = append(edges, edge{[2]int{c, r}, [2]int{c, r + 1}})
		}
		if !isFilled(r, c+1) { // right edge exposed
			edges = append(edges, edge{[2]int{c + 1, r}, [2]int{c + 1, r + 1}})
		}
	}
	if len(edges) == 0 {
		return nil
	}

	adjacency := make(map[[2]int][][2]int)
	for _, e := range edges {
		adjacency[e.a] = append(adjacency[e.a], e.b)
		adjacency[e.b] = append(adjacency[e.b], e.a)
	}

	used := make(map[[2]int]map[[2]int]bool)
	markUsed := func(a, b [2]int) {
		if used[a] == nil {
			used[a] = map[[2]int]bool{}
		}
		used[a][b] = true
		if used[b] == nil {
			used[b] = map[[2]int]bool{}
		}
		used[b][a] = true
	}
	isUsed := func(a, b [2]int) bool { return used[a] != nil && used[a][b] }

	var loops [][][2]int
	for _, e := range edges {
		if isUsed(e.a, e.b) {
			continue
		}
		loop := [][2]int{e.a}
		cur := e.b
		markUsed(e.a, e.b)
		for cur != e.a {
			loop = append(loop, cur)
			next, ok := nextUnused(adjacency, used, cur)
			if !ok {
				break
			}
			markUsed(cur, next)
			cur = next
		}
		loops = append(loops, loop)
	}

	toRing := func(loop [][2]int) Ring {
		ring := make(Ring, len(loop))
		for i, corner := range loop {
			ring[i] = Point{
				X: origin.X + float64(corner[0])*resolution,
				Y: origin.Y + float64(corner[1])*resolution,
			}
		}
		return ring
	}

	var best Ring
	bestArea := -1.0
	for _, loop := range loops {
		if len(loop) < 3 {
			continue
		}
		ring := toRing(loop)
		area := ring.AbsArea()
		if area > bestArea {
			bestArea = area
			best = ring
		}
	}
	return best.CCW()
}

func nextUnused(adjacency map[[2]int][][2]int, used map[[2]int]map[[2]int]bool, cur [2]int) ([2]int, bool) {
	for _, cand := range adjacency[cur] {
		if used[cur] == nil || !used[cur][cand] {
			return cand, true
		}
	}
	return [2]int{}, false
}

// simplifyRing runs Douglas-Peucker simplification on a closed ring to
// remove the stair-step artifacts raster tracing introduces, using epsilon
// as the maximum perpendicular deviation allowed. The ring is treated as a
// path by duplicating its first point at the end, simplified, and the
// duplicate dropped.
func simplifyRing(r Ring, epsilonDist float64) Ring {
	if len(r) < 4 {
		return r
	}
	path := make(Ring, len(r)+1)
	copy(path, r)
	path[len(r)] = r[0]
	simplified := douglasPeucker(path, epsilonDist)
	if len(simplified) >= 2 {
		simplified = simplified[:len(simplified)-1]
	}
	if len(simplified) < 3 {
		return r
	}
	return simplified
}

func douglasPeucker(pts Ring, epsilonDist float64) Ring {
	if len(pts) < 3 {
		return pts
	}
	start, end := pts[0], pts[len(pts)-1]
	maxDist := -1.0
	maxIdx := -1
	for i := 1; i < len(pts)-1; i++ {
		d := distToSegment(pts[i], start, end)
		if d > maxDist {
			maxDist = d
			maxIdx = i
		}
	}
	if maxDist <= epsilonDist {
		return Ring{start, end}
	}
	left := douglasPeucker(pts[:maxIdx+1], epsilonDist)
	right := douglasPeucker(pts[maxIdx:], epsilonDist)
	out := make(Ring, 0, len(left)+len(right)-1)
	out = append(out, left[:len(left)-1]...)
	out = append(out, right...)
	return out
}

// holesWithin returns the subset of holes whose centroid lies inside
// boundary — the vector holes belonging to one surviving raster-split
// piece. Holes are always disjoint from other pieces by construction
// (a hole's centroid can only fall inside the one piece it was excluded
// from), so no hole is ever assigned to more than one piece.
func holesWithin(boundary Ring, holes []Ring) []Ring {
	var out []Ring
	for _, h := range holes {
		if boundary.Contains(h.Centroid()) {
			out = append(out, h)
		}
	}
	return out
}
