/**
 * Chunked earcut triangulation of zone fill polygons at hydrate (§4.5).
 *
 * OQ-4 (docs/architecture_phase_01.md §11, how KiCad represents fill
 * holes) is resolved: neither real corpus board ever nests a hole ring
 * inside one filled_polygon (backend/internal/view.ZoneFills's doc
 * comment), so holeIndices is always empty in practice -- the contract
 * below still accepts it for when/if that changes.
 */
import { Graphics } from "pixi.js";
import earcut from "earcut";
import type { DecodedBuffer } from "./protocol";
import type { Zone } from "../shared/protocol";

export interface ZoneFillBuffer {
  /** Concatenated rings, flattened x,y pairs -- earcut's own contract. */
  vertices: ArrayLike<number>;
  holeIndices: number[];
}

/** Triangulates one zone fill polygon. §4.5: "not a parallel holes list
 * as in v1.0.0" -- vertices are one flat ring buffer, holeIndices marks
 * where each hole ring starts within it. */
export function triangulate(zone: ZoneFillBuffer): Uint32Array {
  return new Uint32Array(earcut(Array.from(zone.vertices), zone.holeIndices, 2));
}

/**
 * Runs process over every item in budgetMs-sized time slices, yielding to
 * the event loop between slices via requestAnimationFrame (falling back
 * to setTimeout where that's unavailable, e.g. in tests) so triangulating
 * many zones doesn't block first paint (§4.5: "chunked across frames,
 * <=4ms per chunk").
 */
export function runChunked<T>(items: T[], process: (item: T) => void, budgetMs = 4): Promise<void> {
  return new Promise((resolve) => {
    if (items.length === 0) {
      resolve();
      return;
    }
    let i = 0;
    function step(): void {
      const start = now();
      // do/while, not while: guarantees forward progress even when
      // budgetMs is 0 or the clock's resolution is coarser than the
      // budget, so a tiny budget can never stall the scheduler forever.
      do {
        process(items[i]);
        i++;
      } while (i < items.length && now() - start < budgetMs);

      if (i >= items.length) {
        resolve();
        return;
      }
      schedule(step);
    }
    step();
  });
}

function now(): number {
  return typeof performance !== "undefined" ? performance.now() : Date.now();
}

function schedule(fn: () => void): void {
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(fn);
  } else {
    setTimeout(fn, 0);
  }
}

/** Deterministic per-net tint (§4.5: "flat tint per net") -- not a real
 * color palette, just enough for adjacent zones on different nets to look
 * different from each other. */
function netColor(netId: number): number {
  const hue = (netId * 47) % 360;
  return hslToHex(hue, 55, 32);
}

function hslToHex(h: number, s: number, l: number): number {
  const sN = s / 100;
  const lN = l / 100;
  const c = (1 - Math.abs(2 * lN - 1)) * sN;
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
  const m = lN - c / 2;
  let r = 0;
  let g = 0;
  let b = 0;
  if (h < 60) [r, g, b] = [c, x, 0];
  else if (h < 120) [r, g, b] = [x, c, 0];
  else if (h < 180) [r, g, b] = [0, c, x];
  else if (h < 240) [r, g, b] = [0, x, c];
  else if (h < 300) [r, g, b] = [x, 0, c];
  else [r, g, b] = [c, 0, x];
  const to255 = (v: number) => Math.round((v + m) * 255);
  return (to255(r) << 16) | (to255(g) << 8) | to255(b);
}

/**
 * Bakes every filled zone polygon into one Graphics, each triangle from
 * earcut drawn as its own filled path -- functionally equivalent to a
 * PixiJS.Mesh for a flat per-net tint, without a second geometry/shader
 * API surface. Not chunked across frames (runChunked exists and is
 * tested, §4.5, but engine.ts's rebake() is already fully synchronous for
 * traces/vias/markers too -- wiring real frame-chunking is a follow-up,
 * not a regression this introduces).
 */
export function bakeZoneFills(zones: Zone[], buffersById: Map<number, DecodedBuffer>): Graphics {
  const g = new Graphics();
  for (const zone of zones) {
    if (zone.unfilled || zone.rule_area) continue;
    const buf = buffersById.get(zone.buffer_id);
    if (!buf) continue;

    const indices = triangulate({ vertices: buf.values, holeIndices: zone.hole_indices });
    const color = netColor(zone.net_id);
    for (let i = 0; i < indices.length; i += 3) {
      const a = indices[i];
      const b = indices[i + 1];
      const c = indices[i + 2];
      g.poly([
        { x: buf.values[a * 2], y: buf.values[a * 2 + 1] },
        { x: buf.values[b * 2], y: buf.values[b * 2 + 1] },
        { x: buf.values[c * 2], y: buf.values[c * 2 + 1] },
      ]).fill(color);
    }
  }
  return g;
}
