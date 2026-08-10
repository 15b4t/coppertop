/**
 * Layer batching / steady-state bake (§4.2): one PixiJS.Graphics per layer
 * holding all traces/vias/pads/silk in world coordinates. No per-footprint
 * display object exists at rest -- only a drag lift (lift.ts) makes a
 * footprint its own container.
 *
 * Scoped to what backend/internal/view currently extracts (see that
 * package's doc comments): traces and vias only, plus a position marker
 * per footprint since pad/silk geometry isn't extracted yet. Zone fills,
 * arcs, the board outline, and real pad shapes are not baked here.
 */
import { Graphics } from "pixi.js";
import type { DecodedBuffer } from "./protocol";
import type { FootprintMeta } from "../shared/protocol";

export interface Segment {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  width: number;
  netId: number;
}

export interface Via {
  x: number;
  y: number;
  diameter: number;
  drill: number;
  netId: number;
  layerMask: number;
}

/** Converts a decoded "traces" buffer (stride 6, §6.3) into segments. Pure
 * and independent of PixiJS, so it's directly testable. */
export function parseTraces(buf: DecodedBuffer): Segment[] {
  if (buf.stride !== 6) {
    throw new Error(`parseTraces: unexpected stride ${buf.stride}, want 6`);
  }
  const segments: Segment[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 6;
    segments.push({
      x1: buf.values[o],
      y1: buf.values[o + 1],
      x2: buf.values[o + 2],
      y2: buf.values[o + 3],
      width: buf.values[o + 4],
      netId: buf.values[o + 5],
    });
  }
  return segments;
}

/** Converts a decoded "vias" buffer (stride 6, §6.3) into vias. */
export function parseVias(buf: DecodedBuffer): Via[] {
  if (buf.stride !== 6) {
    throw new Error(`parseVias: unexpected stride ${buf.stride}, want 6`);
  }
  const vias: Via[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 6;
    vias.push({
      x: buf.values[o],
      y: buf.values[o + 1],
      diameter: buf.values[o + 2],
      drill: buf.values[o + 3],
      netId: buf.values[o + 4],
      layerMask: buf.values[o + 5],
    });
  }
  return vias;
}

/** Bakes every trace segment into one Graphics, world coordinates, one
 * draw call's worth of geometry per layer (§4.2). */
export function bakeTraces(segments: Segment[], color = 0xc87137): Graphics {
  const g = new Graphics();
  for (const seg of segments) {
    g.moveTo(seg.x1, seg.y1).lineTo(seg.x2, seg.y2).stroke({ width: seg.width, color });
  }
  return g;
}

/** Bakes every via as a filled circle at its drill center. */
export function bakeVias(vias: Via[], color = 0xd4af37): Graphics {
  const g = new Graphics();
  for (const via of vias) {
    g.circle(via.x, via.y, via.diameter / 2).fill(color);
  }
  return g;
}

/**
 * Bakes a position marker per footprint, tinted by side (§4.2's back-side
 * distinction, applied here at marker-color granularity only -- there is
 * no per-footprint geometry yet to apply a real scale.x = -1 mirror to;
 * see T-10 in the final status report for what's actually verified).
 */
export function bakeFootprintMarkers(footprints: FootprintMeta[], radius = 0.5): Graphics {
  const g = new Graphics();
  for (const fp of footprints) {
    const color = fp.flipped ? 0x4488ff : 0xff8844;
    g.circle(fp.pos[0], fp.pos[1], radius).fill(color);
  }
  return g;
}
