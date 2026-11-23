/**
 * Live clearance check for the trace tool (tier-2 routing, R-PCB-11/R-PCB-14,
 * docs/history/plan/phase_07.md) -- pure TS, no PixiJS, same testability pattern as
 * routingSnap.ts. Queried at pointer-move rate against a candidate segment
 * (the in-progress trace, not yet sent as a mutation), so this only reports
 * hits for engine.ts to render as a warning -- it never blocks or refuses
 * anything (R-PCB-12's hard-refuse and R-PCB-13's escape hatch are separate,
 * not-yet-built pieces of this phase).
 *
 * Advisory only, same "sound subset of what real kicad-cli DRC would
 * confirm" invariant every other live check in this codebase already
 * follows (pcbLiveChecks.ts's own doc comment, memory: live_drc_soundness_
 * invariant): missing a real clearance violation is acceptable, flagging
 * one kicad-cli wouldn't confirm is not, at any rate. Two things follow
 * from that:
 *
 * 1. The required clearance value must be a real per-project number, never
 *    a hardcoded stand-in -- engine.ts only calls this when the project's
 *    real "Default" net class clearance (setDefaultNetClass) is actually
 *    loaded, and passes that value in rather than this file inventing one.
 * 2. Every pad-shape approximation below is deliberately a SUBSET of the
 *    real pad outline, never a superset. A superset approximation (e.g.
 *    using a pad's full bounding rect for a shape that's actually smaller,
 *    like a roundrect or oval) would make the computed gap SMALLER than
 *    the true gap -- flagging violations the real pad shape wouldn't
 *    actually have. A subset approximation only makes the computed gap
 *    LARGER than true, which can only miss violations, never invent one.
 *    See padClearanceGap's own per-shape comments.
 */
import type { FootprintMeta } from "../shared/protocol";
import { localToWorld, type Point } from "./transform";
import { padWorldOutline, type Pad, type Segment, type Via } from "./bake";

/** The in-progress trace's own geometry -- engine.ts's traceDraw start
 * point through to the current (grid-snapped) pointer position, with
 * whatever width/net/layer the resulting CREATE_TRACE would actually use. */
export interface ClearanceCandidateSegment {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  width: number;
  netId: number;
  layerMask: number;
}

/** One obstacle too close to the candidate -- enough to render a keep-out
 * highlight (R-PCB-14) at its location. `radius` is a rendering size (the
 * obstacle's own extent plus the required clearance), not itself part of
 * the pass/fail math -- see padClearanceGap/segmentClearanceGap/
 * viaClearanceGap for that. */
export interface ClearanceHit {
  x: number;
  y: number;
  radius: number;
}

/** obstacleLayerMask===8 marks a via (or a through-hole pad) that spans
 * every copper layer, so it's always coplanar with any single-layer
 * candidate. Anything else must match exactly -- an F.Cu candidate and an
 * inner-layer obstacle are on physically different copper and never a real
 * clearance concern, the same convention bake.ts/view.buffers.go already
 * use for per-layer coloring. */
function sameLayer(candidateLayerMask: number, obstacleLayerMask: number): boolean {
  return obstacleLayerMask === 8 || obstacleLayerMask === candidateLayerMask;
}

function clamp01(t: number): number {
  return t < 0 ? 0 : t > 1 ? 1 : t;
}

function distPointToSegment(px: number, py: number, x1: number, y1: number, x2: number, y2: number): number {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const lenSq = dx * dx + dy * dy;
  if (lenSq === 0) return Math.hypot(px - x1, py - y1);
  const t = clamp01(((px - x1) * dx + (py - y1) * dy) / lenSq);
  return Math.hypot(px - (x1 + t * dx), py - (y1 + t * dy));
}

function ccw(ax: number, ay: number, bx: number, by: number, cx: number, cy: number): number {
  return (bx - ax) * (cy - ay) - (by - ay) * (cx - ax);
}

function segmentsIntersect(
  ax1: number, ay1: number, ax2: number, ay2: number,
  bx1: number, by1: number, bx2: number, by2: number,
): boolean {
  const d1 = ccw(bx1, by1, bx2, by2, ax1, ay1);
  const d2 = ccw(bx1, by1, bx2, by2, ax2, ay2);
  const d3 = ccw(ax1, ay1, ax2, ay2, bx1, by1);
  const d4 = ccw(ax1, ay1, ax2, ay2, bx2, by2);
  return ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0));
}

/** Distance between two segments -- 0 if they cross, else the minimum of
 * every endpoint-to-other-segment distance (the standard closed-form
 * shortcut: the closest pair between two non-intersecting segments always
 * includes at least one endpoint). */
function distSegToSeg(
  ax1: number, ay1: number, ax2: number, ay2: number,
  bx1: number, by1: number, bx2: number, by2: number,
): number {
  if (segmentsIntersect(ax1, ay1, ax2, ay2, bx1, by1, bx2, by2)) return 0;
  return Math.min(
    distPointToSegment(ax1, ay1, bx1, by1, bx2, by2),
    distPointToSegment(ax2, ay2, bx1, by1, bx2, by2),
    distPointToSegment(bx1, by1, ax1, ay1, ax2, ay2),
    distPointToSegment(bx2, by2, ax1, ay1, ax2, ay2),
  );
}

function pointInPolygon(px: number, py: number, poly: Point[]): boolean {
  let inside = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
    const xi = poly[i].x;
    const yi = poly[i].y;
    const xj = poly[j].x;
    const yj = poly[j].y;
    if (yi > py !== yj > py && px < ((xj - xi) * (py - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

/** Distance from a segment to a convex (or any simple) polygon -- 0 if
 * either endpoint is inside the polygon or the segment crosses an edge,
 * else the minimum distance to any edge. */
function distSegToPolygon(x1: number, y1: number, x2: number, y2: number, poly: Point[]): number {
  if (pointInPolygon(x1, y1, poly) || pointInPolygon(x2, y2, poly)) return 0;
  let best = Infinity;
  for (let i = 0; i < poly.length; i++) {
    const a = poly[i];
    const b = poly[(i + 1) % poly.length];
    const d = distSegToSeg(x1, y1, x2, y2, a.x, a.y, b.x, b.y);
    if (d < best) best = d;
  }
  return best;
}

/** Edge-to-edge gap between the candidate and one pad, or null if this pad
 * isn't a real clearance concern for the candidate at all (different
 * copper layer, or the same net -- same-net copper is never a clearance
 * violation against itself, and this is sound even for net 0/"no net":
 * skipping only ever suppresses a check, which can miss a real violation
 * between two genuinely separate unconnected islands that happen to share
 * netId 0, never invent one that isn't there). */
function padClearanceGap(fp: FootprintMeta, pad: Pad, seg: ClearanceCandidateSegment): number | null {
  if (!sameLayer(seg.layerMask, pad.layerMask)) return null;
  if (pad.netId === seg.netId) return null;
  const halfWidth = seg.width / 2;

  if (pad.shape === 2) {
    // Circle: exact. min(w,h) rather than w in case the two ever differ --
    // the smaller value is the safe (subset) choice either way.
    const center = localToWorld(fp, { x: pad.localX, y: pad.localY });
    const radius = Math.min(pad.sizeW, pad.sizeH) / 2;
    return distPointToSegment(center.x, center.y, seg.x1, seg.y1, seg.x2, seg.y2) - radius - halfWidth;
  }
  if (pad.shape === 1) {
    // Rect: exact -- padWorldOutline's corners for shape 1 are the real
    // pad boundary, not an approximation.
    const poly = padWorldOutline(fp, pad);
    return distSegToPolygon(seg.x1, seg.y1, seg.x2, seg.y2, poly) - halfWidth;
  }
  if (pad.shape === 3 || pad.shape === 4) {
    // Oval/roundrect: this buffer carries no true stadium/corner-radius
    // geometry (bake.ts's padLocalOutline comment), and that shape's own
    // ellipse/rect approximation isn't verified as a strict subset of the
    // real outline in every case -- so rather than reuse it here, fall
    // back to the one shape that IS always a subset of any rect-bounded
    // pad regardless of how its corners are shaped: the circle inscribed
    // in the pad's own half-width/half-height, centered on the pad. Real
    // for a Euclidean rect/oval/roundrect of half-dims (hw, hh): rounding
    // or capping the corners only ever removes area near the corners,
    // never inside a circle of radius min(hw, hh) centered at the middle,
    // since that circle's own extent along either axis never exceeds
    // min(hw, hh) in the first place.
    const center = localToWorld(fp, { x: pad.localX, y: pad.localY });
    const radius = Math.min(pad.sizeW, pad.sizeH) / 2;
    return distPointToSegment(center.x, center.y, seg.x1, seg.y1, seg.x2, seg.y2) - radius - halfWidth;
  }
  // shape 5 (trapezoid) / 6 (custom): the trapezoid's delta and the custom
  // outline aren't in this buffer at all, so there's no way to derive a
  // safe subset shape without guessing -- a disclosed gap, not a guess
  // (same "don't invent a format/geometry fact" rule CLAUDE.md applies
  // everywhere else), same posture as DuplicateObject's zone exclusion.
  return null;
}

/** Edge-to-edge gap between the candidate and one existing trace segment. */
function segmentClearanceGap(obstacle: Segment, seg: ClearanceCandidateSegment): number | null {
  if (!sameLayer(seg.layerMask, obstacle.layerMask)) return null;
  if (obstacle.netId === seg.netId) return null;
  return (
    distSegToSeg(seg.x1, seg.y1, seg.x2, seg.y2, obstacle.x1, obstacle.y1, obstacle.x2, obstacle.y2) -
    seg.width / 2 -
    obstacle.width / 2
  );
}

/** Edge-to-edge gap between the candidate and one existing via. */
function viaClearanceGap(obstacle: Via, seg: ClearanceCandidateSegment): number | null {
  if (!sameLayer(seg.layerMask, obstacle.layerMask)) return null;
  if (obstacle.netId === seg.netId) return null;
  const radius = obstacle.diameter / 2;
  return distPointToSegment(obstacle.x, obstacle.y, seg.x1, seg.y1, seg.x2, seg.y2) - radius - seg.width / 2;
}

interface PadEntry {
  fp: FootprintMeta;
  pad: Pad;
}

/** R-PCB-11's "obstacle index over active-layer copper, queried at
 * pointer-move rate" -- a real bucketed index, not a linear scan, per a
 * real measurement this feature's own real-browser verification took
 * against the `large` corpus board's actual object count (6883 pads +
 * 24858 segments): a plain per-move linear scan over that many objects
 * cost ~4ms/call on this sandbox's CPU alone (no browser/GPU, same
 * disclosed-limitation caveat docs/history/spikes/phase02_tier2_latency_spike.md's
 * own measurement already carries) -- real, non-negligible relative to
 * the ≤16ms visualization-update budget (docs/history/plan/phase_07.md §5) once
 * stacked with the rest of a pointermove handler's per-frame work. Built
 * ONCE per trace-draw gesture (engine.ts's beginTraceDraw), not per
 * pointermove -- the board's own geometry can't change mid-gesture from
 * this same client's own actions, so one build amortizes across every
 * move of that gesture. Buckets each obstacle under every cell its own
 * (already clearance-agnostic) bounding box touches -- same convention as
 * hittest.ts's SpatialGrid, generalized from a point query to a bbox-range
 * query, which a single fixed pointer position can't express but a moving
 * candidate segment's own extent needs. */
export class ClearanceIndex {
  private readonly bucketSize: number;
  private readonly padBuckets = new Map<string, PadEntry[]>();
  private readonly segBuckets = new Map<string, Segment[]>();
  private readonly viaBuckets = new Map<string, Via[]>();

  constructor(footprints: FootprintMeta[], pads: Pad[], traces: Segment[], vias: Via[], bucketSize = 5) {
    this.bucketSize = bucketSize;
    for (const fp of footprints) {
      const [start, end] = fp.pad_range;
      for (let i = start; i < end && i < pads.length; i++) {
        const pad = pads[i];
        const center = localToWorld(fp, { x: pad.localX, y: pad.localY });
        const r = Math.max(pad.sizeW, pad.sizeH) / 2;
        this.insert(this.padBuckets, center.x - r, center.y - r, center.x + r, center.y + r, { fp, pad });
      }
    }
    for (const seg of traces) {
      const r = seg.width / 2;
      this.insert(
        this.segBuckets,
        Math.min(seg.x1, seg.x2) - r,
        Math.min(seg.y1, seg.y2) - r,
        Math.max(seg.x1, seg.x2) + r,
        Math.max(seg.y1, seg.y2) + r,
        seg,
      );
    }
    for (const v of vias) {
      const r = v.diameter / 2;
      this.insert(this.viaBuckets, v.x - r, v.y - r, v.x + r, v.y + r, v);
    }
  }

  private keysFor(minX: number, minY: number, maxX: number, maxY: number): string[] {
    const x0 = Math.floor(minX / this.bucketSize);
    const x1 = Math.floor(maxX / this.bucketSize);
    const y0 = Math.floor(minY / this.bucketSize);
    const y1 = Math.floor(maxY / this.bucketSize);
    const keys: string[] = [];
    for (let bx = x0; bx <= x1; bx++) {
      for (let by = y0; by <= y1; by++) keys.push(`${bx},${by}`);
    }
    return keys;
  }

  private insert<T>(map: Map<string, T[]>, minX: number, minY: number, maxX: number, maxY: number, item: T): void {
    for (const key of this.keysFor(minX, minY, maxX, maxY)) {
      const bucket = map.get(key);
      if (bucket) bucket.push(item);
      else map.set(key, [item]);
    }
  }

  private queryUnique<T>(map: Map<string, T[]>, minX: number, minY: number, maxX: number, maxY: number): T[] {
    const seen = new Set<T>();
    for (const key of this.keysFor(minX, minY, maxX, maxY)) {
      const bucket = map.get(key);
      if (!bucket) continue;
      for (const item of bucket) seen.add(item);
    }
    return [...seen];
  }

  padsNear(minX: number, minY: number, maxX: number, maxY: number): PadEntry[] {
    return this.queryUnique(this.padBuckets, minX, minY, maxX, maxY);
  }

  segmentsNear(minX: number, minY: number, maxX: number, maxY: number): Segment[] {
    return this.queryUnique(this.segBuckets, minX, minY, maxX, maxY);
  }

  viasNear(minX: number, minY: number, maxX: number, maxY: number): Via[] {
    return this.queryUnique(this.viaBuckets, minX, minY, maxX, maxY);
  }
}

/** Every obstacle within clearanceMm of the candidate segment's edge --
 * engine.ts calls this at pointer-move rate while a trace is being drawn,
 * only when a real (non-guessed) clearanceMm value is available. Queries
 * `index` for just the obstacles whose own bbox overlaps the candidate's
 * bbox expanded by its own half-width plus clearanceMm (obstacle bboxes
 * were already padded by their own radius/half-width at index-build time,
 * so this combined expansion exactly covers every obstacle that could
 * possibly be within clearanceMm -- some false-positive candidates from
 * this coarse bbox pass are expected and fine, since the exact per-shape
 * math below still gates every real hit; it only matters that this pass
 * never excludes a real one). */
export function findClearanceViolations(
  seg: ClearanceCandidateSegment,
  clearanceMm: number,
  index: ClearanceIndex,
): ClearanceHit[] {
  const halfWidth = seg.width / 2;
  const pad = halfWidth + clearanceMm;
  const minX = Math.min(seg.x1, seg.x2) - pad;
  const maxX = Math.max(seg.x1, seg.x2) + pad;
  const minY = Math.min(seg.y1, seg.y2) - pad;
  const maxY = Math.max(seg.y1, seg.y2) + pad;

  const hits: ClearanceHit[] = [];

  for (const { fp, pad: p } of index.padsNear(minX, minY, maxX, maxY)) {
    const gap = padClearanceGap(fp, p, seg);
    if (gap !== null && gap < clearanceMm) {
      const center = localToWorld(fp, { x: p.localX, y: p.localY });
      hits.push({ x: center.x, y: center.y, radius: Math.max(p.sizeW, p.sizeH) / 2 + clearanceMm });
    }
  }
  for (const t of index.segmentsNear(minX, minY, maxX, maxY)) {
    const gap = segmentClearanceGap(t, seg);
    if (gap !== null && gap < clearanceMm) {
      hits.push({ x: (t.x1 + t.x2) / 2, y: (t.y1 + t.y2) / 2, radius: t.width / 2 + clearanceMm });
    }
  }
  for (const v of index.viasNear(minX, minY, maxX, maxY)) {
    const gap = viaClearanceGap(v, seg);
    if (gap !== null && gap < clearanceMm) {
      hits.push({ x: v.x, y: v.y, radius: v.diameter / 2 + clearanceMm });
    }
  }
  return hits;
}
