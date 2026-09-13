package zonefill

// FillAlgorithmVersion identifies the current geometric behavior of Fill.
//
// Bump this constant, in the SAME commit, whenever a change to this
// package alters what polygons Fill produces for the same Input --
// boundary-clipping behavior, thermal-relief fallback rules, island/raster
// connectivity detection, arc tessellation resolution, or anything else
// observable in Result.Regions/Warnings/Degraded. A change that only
// affects performance or internal structure without changing output (e.g.
// the stitchGrid speedup in internal/session/create_zone.go) does NOT need
// a bump.
//
// Why this matters: internal/session.Replay does not store a snapshot of
// each historical board state -- reconstructing an old revision re-runs
// CreateZone, which calls Fill again, against whatever this package's CODE
// currently does. If Fill's output ever silently differs from what it
// produced when a given CREATE_ZONE command was first logged, replaying
// that old log row reproduces DIFFERENT geometry than what the user's
// board actually contained -- a silent divergence with no error. This
// constant is the version tag internal/session's CREATE_ZONE log rows
// carry precisely so replay can detect that divergence and use the
// originally-stored geometry instead of trusting a recompute. See
// internal/session/create_zone.go's StoredZoneFill and replay.go's
// ActionCreateZone case, and docs/architecture/storage-and-revisions.md's
// "Replay purity (why this all has to be argued, not assumed)" section.
//
// This project has already shipped exactly the kind of change this
// constant exists to catch, without bumping anything, because it didn't
// exist yet: commit 867d065 (2026-09-01) changed thermal-relief fallback
// behavior for small vias, and the boundary-clipping/tessellation/
// raster-noise-floor changes landed 2026-09-03 (fill.go's ClipConvex path,
// the arcSeg 16->32 increase, and islands.go's single-cell raster-noise
// fix). Both are real, cited precedents for the exact failure mode this
// guards against -- not a hypothetical.
//
// Format is a date tag (the day the output-affecting behavior described
// above last changed) rather than an invented semver scheme: a plain
// string equality check is all any caller needs, and a date is the
// cheapest thing to bump correctly and to eyeball in a diff.
const FillAlgorithmVersion = "2026-09-03"
