/**
 * Align/distribute tool (editor table-stakes pass, 2026-09-16): pure
 * geometry, no PixiJS/protocol -- same testability pattern as
 * routingSnap.ts/pcbLiveChecks.ts. engine.ts's alignSelected is the only
 * caller: it builds AlignItem[] from the footprint subset of the current
 * multi-selection (computeFootprintBBox for each one's current world
 * bbox), calls computeAlignedPositions, then sends one MOVE_COMPONENT per
 * result to that ABSOLUTE (x, y) -- unlike a drag/moveSelectedMany, which
 * applies one shared delta to every lifted footprint, align computes a
 * DIFFERENT target per footprint, so there is no single shared delta to
 * reuse that code path with.
 *
 * left/right/top/bottom align every item's bbox edge to the outermost
 * edge among the whole group (the common convention across CAD/graphics
 * tools). centerX/centerY align every item's bbox center to the group's
 * OVERALL bounding-box center -- a deliberate, documented choice (KiCad's
 * own exact center-alignment anchor was not independently re-verified
 * against a running KiCad instance for this pass; flagged here rather
 * than silently assumed identical). distributeX/distributeY space every
 * item's bbox edges with equal gaps between consecutive items sorted along
 * that axis, keeping the two outermost items fixed in place -- standard
 * "distribute" semantics, needs at least 3 items to mean anything (2 items
 * have only one gap, nothing to equalize).
 */
import type { BBox } from "./hittest";

export type AlignMode = "left" | "right" | "top" | "bottom" | "centerX" | "centerY" | "distributeX" | "distributeY";

export interface AlignItem {
  uuid: string;
  x: number;
  y: number;
  bbox: BBox;
}

export interface AlignResult {
  uuid: string;
  x: number;
  y: number;
}

function edgeAlign(items: AlignItem[], mode: "left" | "right" | "top" | "bottom"): AlignResult[] {
  switch (mode) {
    case "left": {
      const target = Math.min(...items.map((i) => i.bbox.minX));
      return items.map((i) => ({ uuid: i.uuid, x: i.x + (target - i.bbox.minX), y: i.y }));
    }
    case "right": {
      const target = Math.max(...items.map((i) => i.bbox.maxX));
      return items.map((i) => ({ uuid: i.uuid, x: i.x + (target - i.bbox.maxX), y: i.y }));
    }
    case "top": {
      const target = Math.min(...items.map((i) => i.bbox.minY));
      return items.map((i) => ({ uuid: i.uuid, x: i.x, y: i.y + (target - i.bbox.minY) }));
    }
    case "bottom": {
      const target = Math.max(...items.map((i) => i.bbox.maxY));
      return items.map((i) => ({ uuid: i.uuid, x: i.x, y: i.y + (target - i.bbox.maxY) }));
    }
  }
}

function centerAlign(items: AlignItem[], axis: "x" | "y"): AlignResult[] {
  if (axis === "x") {
    const min = Math.min(...items.map((i) => i.bbox.minX));
    const max = Math.max(...items.map((i) => i.bbox.maxX));
    const target = (min + max) / 2;
    return items.map((i) => {
      const center = (i.bbox.minX + i.bbox.maxX) / 2;
      return { uuid: i.uuid, x: i.x + (target - center), y: i.y };
    });
  }
  const min = Math.min(...items.map((i) => i.bbox.minY));
  const max = Math.max(...items.map((i) => i.bbox.maxY));
  const target = (min + max) / 2;
  return items.map((i) => {
    const center = (i.bbox.minY + i.bbox.maxY) / 2;
    return { uuid: i.uuid, x: i.x, y: i.y + (target - center) };
  });
}

function distribute(items: AlignItem[], axis: "x" | "y"): AlignResult[] {
  if (items.length < 3) return [];
  const lo = axis === "x" ? (i: AlignItem) => i.bbox.minX : (i: AlignItem) => i.bbox.minY;
  const hi = axis === "x" ? (i: AlignItem) => i.bbox.maxX : (i: AlignItem) => i.bbox.maxY;
  const sorted = [...items].sort((a, b) => lo(a) - lo(b));
  const first = sorted[0];
  const last = sorted[sorted.length - 1];
  const totalSpan = hi(last) - lo(first);
  const totalSize = sorted.reduce((sum, i) => sum + (hi(i) - lo(i)), 0);
  const gap = (totalSpan - totalSize) / (sorted.length - 1);

  const results: AlignResult[] = [];
  let cursor = lo(first);
  for (const item of sorted) {
    const size = hi(item) - lo(item);
    const targetLo = cursor;
    if (axis === "x") {
      results.push({ uuid: item.uuid, x: item.x + (targetLo - item.bbox.minX), y: item.y });
    } else {
      results.push({ uuid: item.uuid, x: item.x, y: item.y + (targetLo - item.bbox.minY) });
    }
    cursor = targetLo + size + gap;
  }
  return results;
}

/** Computes each item's new (x, y) for the given mode. Returns [] if there
 * aren't enough items for the mode to mean anything (fewer than 2 for any
 * edge/center mode, fewer than 3 for a distribute mode). */
export function computeAlignedPositions(items: AlignItem[], mode: AlignMode): AlignResult[] {
  if (items.length < 2) return [];
  switch (mode) {
    case "left":
    case "right":
    case "top":
    case "bottom":
      return edgeAlign(items, mode);
    case "centerX":
      return centerAlign(items, "x");
    case "centerY":
      return centerAlign(items, "y");
    case "distributeX":
      return distribute(items, "x");
    case "distributeY":
      return distribute(items, "y");
  }
}
