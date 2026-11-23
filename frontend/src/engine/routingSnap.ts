/**
 * Routing tools' snap-to-pad/track/via lookup (tier-2 routing increment 1,
 * docs/history/plan/phase_07.md's R-PCB-10..14 -- this is the foundational piece
 * the rest depends on, not the live-clearance/walkaround parts themselves).
 * Pure TS, no PixiJS -- same testability pattern as pcbLiveChecks.ts.
 */
import type { FootprintMeta } from "../shared/protocol";
import { localToWorld } from "./transform";
import type { Pad, Segment, Via } from "./bake";

/** A snap target within snapRadiusMm of a query point: an existing pad
 * center, trace endpoint, or via center, and the net (0 if unrouted) it
 * should be inherited from. */
export interface SnapCandidate {
  x: number;
  y: number;
  netId: number;
}

/** Finds the nearest pad/trace-endpoint/via within radiusMm of (x, y), or
 * null if nothing is close enough -- engine.ts's resolveSnap uses this to
 * decide where a trace/via placement point actually lands and which net
 * (if any) it inherits, closing RoutingPanel's former "net assignment
 * isn't built yet" gap.
 *
 * Deliberately a plain linear scan over already-decoded board state, not
 * a SpatialGrid: this only runs once per trace/via placement click
 * (pointerdown/pointerup), never at pointermove rate, so there is no
 * latency budget pushing toward a bucketed lookup the way there will be
 * for a real per-move obstacle/clearance query (a separate, not-yet-built
 * piece of tier-2 routing, docs/history/plan/phase_07.md's R-PCB-11) -- and a
 * plain nearest-wins scan sidesteps SpatialGrid.hitTest's smallest-area
 * tie-break, which would be a real correctness risk here: every candidate
 * here has the identical radiusMm-square bbox, so two pads at a tight
 * pitch could otherwise tie and resolve to whichever happened to be
 * inserted first, silently inheriting the wrong net. */
export function findSnapCandidate(
  x: number,
  y: number,
  radiusMm: number,
  footprints: FootprintMeta[],
  pads: Pad[],
  traces: Segment[],
  vias: Via[],
): SnapCandidate | null {
  let best: SnapCandidate | null = null;
  let bestDist = radiusMm;
  const consider = (cx: number, cy: number, netId: number) => {
    const d = Math.hypot(cx - x, cy - y);
    if (d <= bestDist) {
      bestDist = d;
      best = { x: cx, y: cy, netId };
    }
  };
  for (const fp of footprints) {
    const [start, end] = fp.pad_range;
    for (let i = start; i < end && i < pads.length; i++) {
      const pad = pads[i];
      const world = localToWorld(fp, { x: pad.localX, y: pad.localY });
      consider(world.x, world.y, pad.netId);
    }
  }
  for (const seg of traces) {
    consider(seg.x1, seg.y1, seg.netId);
    consider(seg.x2, seg.y2, seg.netId);
  }
  for (const via of vias) {
    consider(via.x, via.y, via.netId);
  }
  return best;
}
