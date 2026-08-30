// Bounding-box computation for the schematic editor's hit-test grid
// (../hittest.ts's SpatialGrid, reused as-is -- it's a generic, PixiJS-free
// module already documented as independently testable, not PCB-specific
// despite living in ../). A symbol's real extent is its body graphics'
// world-space bounds (rectangles/circles/polylines/pin endpoints,
// transformed by symbolTransform), not just its placement origin --
// otherwise a click anywhere except the exact (x, y) coordinate would miss.
import type { BBox } from "../hittest";
import { applyWorldTransform, pinEndpoint, symbolTransform } from "./transform";
import type { SchSymbolDef } from "../../ui/api";

/** The pose fields symbolWorldBBox needs -- matches SchSymbolInstance's own
 * shape (src/ui/api.ts) but declared narrowly here so a caller building a
 * pose from a live drag (position/angle changed, not yet round-tripped
 * through a full SchSymbolInstance) doesn't need to fabricate unrelated
 * fields. */
export interface SymbolPose {
  x: number;
  y: number;
  angle: number;
  mirror?: string;
  unit: number;
}

function unionPoint(bbox: BBox, p: { x: number; y: number }): void {
  bbox.minX = Math.min(bbox.minX, p.x);
  bbox.minY = Math.min(bbox.minY, p.y);
  bbox.maxX = Math.max(bbox.maxX, p.x);
  bbox.maxY = Math.max(bbox.maxY, p.y);
}

/** Computes a placed symbol instance's world-space bounding box from its
 * definition's real body/pin graphics -- must be recomputed from current
 * position/angle/mirror after every move/rotate/mirror, never cached,
 * same rule ../hittest.ts's own doc comment already establishes for
 * footprint bboxes. */
export function symbolWorldBBox(sym: SymbolPose, def: SchSymbolDef): BBox {
  const t = symbolTransform(sym);
  const bbox: BBox = { minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity };

  for (const r of def.rectangles ?? []) {
    if (r.unit !== 0 && r.unit !== sym.unit) continue;
    unionPoint(bbox, applyWorldTransform({ x: r.x1, y: r.y1 }, t));
    unionPoint(bbox, applyWorldTransform({ x: r.x2, y: r.y2 }, t));
  }
  for (const c of def.circles ?? []) {
    if (c.unit !== 0 && c.unit !== sym.unit) continue;
    unionPoint(bbox, applyWorldTransform({ x: c.cx - c.r, y: c.cy - c.r }, t));
    unionPoint(bbox, applyWorldTransform({ x: c.cx + c.r, y: c.cy + c.r }, t));
  }
  for (const p of def.polylines ?? []) {
    if (p.unit !== 0 && p.unit !== sym.unit) continue;
    for (const pt of p.points) unionPoint(bbox, applyWorldTransform(pt, t));
  }
  for (const pin of def.pins ?? []) {
    if (pin.unit !== 0 && pin.unit !== sym.unit) continue;
    unionPoint(bbox, applyWorldTransform({ x: pin.x, y: pin.y }, t));
    unionPoint(bbox, applyWorldTransform(pinEndpoint(pin), t));
  }

  if (!Number.isFinite(bbox.minX)) {
    // No real graphics resolved (e.g. an unresolved lib_id) -- a small
    // point box around the origin so the instance is still faintly
    // selectable rather than invisible to hit-test entirely.
    return { minX: sym.x - 1, minY: sym.y - 1, maxX: sym.x + 1, maxY: sym.y + 1 };
  }
  // A small pad: real symbol strokes have nonzero width, and a bbox
  // computed from centerline points alone would make an edge click miss.
  const pad = 0.3;
  return { minX: bbox.minX - pad, minY: bbox.minY - pad, maxX: bbox.maxX + pad, maxY: bbox.maxY + pad };
}

/** A small fixed-size box around a point object (junction/no_connect/label
 * origin) -- these have no body graphics to derive an extent from. */
export function pointBBox(x: number, y: number, radius = 1): BBox {
  return { minX: x - radius, minY: y - radius, maxX: x + radius, maxY: y + radius };
}

/** A wire's bounding box is just its two endpoints' envelope, matching
 * ../bake.ts's own Wire shape (first/last point only). */
export function wireBBox(x1: number, y1: number, x2: number, y2: number): BBox {
  const pad = 0.3;
  return {
    minX: Math.min(x1, x2) - pad,
    minY: Math.min(y1, y2) - pad,
    maxX: Math.max(x1, x2) + pad,
    maxY: Math.max(y1, y2) + pad,
  };
}
