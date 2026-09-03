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
// Two things are deliberately NOT attempted in full generality, and are
// surfaced here rather than silently approximated:
//
//  1. An obstacle whose clearance/gap ring is not fully contained within
//     the zone outline (straddles or exits the outline boundary) is clipped
//     EXACTLY via Sutherland–Hodgman polygon clipping (see IsConvex/
//     ClipConvex in geometry.go) whenever the hole itself is convex — which
//     covers the overwhelming majority of real cases, since every plain
//     clearance ring and every thermal pad disc this package ever builds is
//     convex (only a ThermalReliefHoles spoke-gap wedge can be non-convex).
//     Only a non-convex hole straddling the boundary — in practice limited
//     to an exotic thermal spoke-gap wedge landing right on the outline
//     edge — still falls back to the old conservative skip-with-warning:
//     precise boolean clipping of a non-convex clip polygon against a
//     non-convex outline is a real Weiler–Atherton-shaped problem this
//     package does not implement, so that rare case is skipped rather than
//     risking an incorrect clip (conservative: a bit more copper than
//     KiCad would produce, never a hole in the wrong place).
//  2. Thermal-relief spokes are only modeled for circular/oval obstacles
//     (the common case for THT pads and vias). A thermally-relieved
//     rectangular/custom-shaped pad — where spoke geometry isn't modeled —
//     is solid-connected instead (no clearance hole at all), with a
//     warning: the pad's own footprint becomes part of the pour, which is
//     manufacturable and electrically correct, unlike this package's
//     earlier behavior (a spoke-less clearance ring), which isolated the
//     pad from the pour it was supposed to connect to — see
//     ThermalReliefHoles and the ConnectThermal fallback in fill.go. Real
//     rect/round-rect thermal spokes remain unimplemented; solid-connect is
//     an interim, disclosed substitute, not the general answer.
//
// Island connectivity (whether clearance holes collectively pinch a pour
// into two or more disconnected copper regions) is resolved with a bounded
// raster flood-fill rather than exact vector polygon splitting — see
// islands.go for why, and its own doc comment for the precision tradeoff.
// The common case (no split) never touches the raster path at all: it is
// detected and returned as the exact original vector outline unchanged.
package zonefill
