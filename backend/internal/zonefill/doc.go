// Package zonefill computes in-house copper zone fills for .kicad_pcb
// zones, resolving OQ-3 (docs/architecture/phase_02.md, docs/plan/phase_02.md
// RK-4): given a zone's outline polygon and the copper objects it must clear
// on the same layer/net context (pads, tracks, vias, other zones), it
// produces the filled-copper geometry — a polygon (or several, when the
// pour is physically split by exclusions) with holes cut around clearance
// and thermal-relief exclusions, with sub-threshold isolated islands
// removed. This is the same kind of geometry KiCad itself stores as
// (filled_polygon ...) nodes inside a (zone ...) node.
//
// This package is self-contained: it has no dependency on internal/kicad,
// internal/session, internal/ws, or any protocol type, and exposes only
// plain geometry types (Point, Ring) plus the Fill entry point. Translating
// an AST (zone ...) node and its layer's real copper objects into an Input,
// and translating a Result back into (filled_polygon ...) nodes (KiCad
// itself flattens holes into a single "keyhole-stitched" ring per fragment;
// this package instead returns an explicit outer-ring-plus-holes structure,
// which is an equivalent, more directly useful representation — see
// FilledRegion) is an explicit follow-up task, not done here.
//
// # Scope and disclosed gaps
//
// Obstacle shapes this package models (circle, rect, rounded-rect, oval,
// or an arbitrary caller-supplied polygon) are all convex, which is what
// makes exact outward offsetting (Expand) tractable: a Minkowski sum of a
// convex polygon with a disc is itself always a valid simple convex
// polygon. Zone outlines and other subject rings need not be convex (real
// corpus outlines aren't, see fill_corpus_test.go) and are not offset by
// this package at all — only obstacles are.
//
// Two things are deliberately NOT attempted, and are surfaced here rather
// than silently approximated:
//
//  1. An obstacle whose clearance/gap ring is not fully contained within
//     the zone outline (straddles or exits the outline boundary) is skipped
//     with a warning rather than clipped — precise boolean clipping of a
//     convex hole against a non-convex outline is a real Weiler–Atherton-
//     shaped problem this package does not implement. In practice this is
//     rare: obstacles are normally drawn well inside the pour they
//     interact with. Skipping means the computed fill is *conservative*
//     (a bit more copper than KiCad would produce), never a hole in the
//     wrong place.
//  2. Thermal-relief spokes are only modeled for circular/oval obstacles
//     (the common case for THT pads and vias). A thermally-relieved
//     rectangular/custom-shaped pad falls back to a full (spoke-less)
//     clearance hole, with a warning — see ThermalReliefHoles.
//
// Island connectivity (whether clearance holes collectively pinch a pour
// into two or more disconnected copper regions) is resolved with a bounded
// raster flood-fill rather than exact vector polygon splitting — see
// islands.go for why, and its own doc comment for the precision tradeoff.
// The common case (no split) never touches the raster path at all: it is
// detected and returned as the exact original vector outline unchanged.
package zonefill
