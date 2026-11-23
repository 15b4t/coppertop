/**
 * Chunked earcut triangulation of zone fill polygons at hydrate.
 *
 * OQ-4 (docs/history/plan/phase_01.md §11, how KiCad represents fill
 * holes) is resolved: neither real corpus board ever nests a hole ring
 * inside one filled_polygon (backend/internal/view.ZoneFills's doc
 * comment), so holeIndices is always empty in practice -- the contract
 * below still accepts it for when/if that changes.
 */
import { Container, MeshSimple, Texture } from "pixi.js";
import earcut from "earcut";
import type { DecodedBuffer } from "./protocol";
import type { Zone } from "../shared/protocol";
import { classifyZoneLayer } from "./realLayers";

export interface ZoneFillBuffer {
  /** Concatenated rings, flattened x,y pairs -- earcut's own contract. */
  vertices: ArrayLike<number>;
  holeIndices: number[];
}

/** Triangulates one zone fill polygon. "Not a parallel holes list
 * as in v1.0.0" -- vertices are one flat ring buffer, holeIndices marks
 * where each hole ring starts within it. earcut indexes `vertices`
 * directly (it only needs `.length` and numeric indexing), so a
 * Float32Array is passed straight through -- no Array.from copy, which
 * matters here: the large corpus board has single polygons over 100k
 * vertices). */
export function triangulate(zone: ZoneFillBuffer): Uint32Array {
  return new Uint32Array(earcut(zone.vertices, zone.holeIndices, 2));
}

/**
 * Runs process over every item in budgetMs-sized time slices, yielding to
 * the event loop between slices via requestAnimationFrame (falling back
 * to setTimeout where that's unavailable, e.g. in tests) so triangulating
 * many zones doesn't block first paint ("chunked across frames,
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

/** Deterministic per-net tint ("flat tint per net") -- not a real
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

/** Builds one flat-tinted Mesh for a single triangulated zone polygon
 * ("Zone fills render as PixiJS.Mesh with a flat tint per net").
 * Texture.WHITE + Container's own `.tint` gives a solid-color fill with
 * PixiJS's default mesh shader -- no custom GLSL needed, and no per-vertex
 * color attribute, since every triangle in one polygon shares one net. */
function buildZoneMesh(vertices: ArrayLike<number>, indices: Uint32Array, color: number): MeshSimple {
  const positions = vertices instanceof Float32Array ? vertices : Float32Array.from(vertices);
  const mesh = new MeshSimple({ texture: Texture.WHITE, vertices: positions, indices });
  mesh.tint = color;
  return mesh;
}

export interface BakeZoneFillsOptions {
  /** Time slice per triangulated polygon batch, forwarded to runChunked. */
  budgetMs?: number;
  /** Checked before triangulating each remaining polygon; once it returns
   * false the rest of the run degrades to a cheap no-op scan instead of
   * spending CPU triangulating for a board this bake is no longer for (see
   * engine.ts's zoneBakeGeneration: a fresh BOARD_LOAD/RESYNC starts a new
   * bake into a new Container rather than cancelling this one, so without
   * this check a stale in-flight bake would keep competing for main-thread
   * time against the new board's own chunked bake). */
  shouldContinue?: () => boolean;
}

/** The two independently-toggled real-layer containers a zone's fill can
 * land in (engine.ts's zoneFrontGroup/zoneBackGroup, both children of the
 * single cache-identity zoneLayer -- see addOrRebuildZoneLayer). */
export interface ZoneFillContainers {
  front: Container;
  back: Container;
}

/**
 * Triangulates and bakes every filled zone polygon into `containers.front`/
 * `containers.back` (real-layer visibility's per-side split, routed by each
 * zone's own `layer` field via classifyZoneLayer), one Mesh per polygon per
 * side, budgetMs at a time. An inner-layer zone (classified "both" under
 * OQ-5's "either F.Cu or B.Cu" rule) gets a Mesh built into EACH container
 * from the SAME already-triangulated vertex/index data -- buildZoneMesh is
 * a cheap MeshSimple wrapper, so this is "append the same triangulated mesh
 * data twice," not a second earcut pass. This is safe here (unlike copper's
 * own front/back/both split, see realLayers.ts's copperBucketForMask doc
 * comment) because a zone fill is never alpha-dimmed by net highlighting --
 * two identical opaque meshes drawn on top of each other look exactly like
 * one, so there is no double-opacity cost to appearing in both containers
 * when both are visible (the common default state).
 *
 * Appends directly to each container rather than returning a finished
 * display object, so a caller can add the (initially empty) containers to
 * the scene graph immediately and watch them fill in over several frames
 * without blocking first paint -- the large corpus board has single
 * inner-copper-layer pours over 100k vertices each, and earcut alone takes
 * seconds on the full set run synchronously (verified against real corpus
 * data), so chunking here isn't precautionary.
 */
export function bakeZoneFillsChunked(
  containers: ZoneFillContainers,
  zones: Zone[],
  buffersById: Map<number, DecodedBuffer>,
  options: BakeZoneFillsOptions = {},
): Promise<void> {
  const { budgetMs = 4, shouldContinue } = options;
  const renderable = zones.filter((z) => !z.unfilled && !z.rule_area && buffersById.has(z.buffer_id));

  return runChunked(
    renderable,
    (zone) => {
      if (shouldContinue && !shouldContinue()) return;
      const buf = buffersById.get(zone.buffer_id);
      if (!buf) return;
      const indices = triangulate({ vertices: buf.values, holeIndices: zone.hole_indices });
      if (indices.length === 0) return;
      const color = netColor(zone.net_id);
      const side = classifyZoneLayer(zone.layer);
      if (side === "F.Cu" || side === "both") {
        containers.front.addChild(buildZoneMesh(buf.values, indices, color));
      }
      if (side === "B.Cu" || side === "both") {
        containers.back.addChild(buildZoneMesh(buf.values, indices, color));
      }
    },
    budgetMs,
  );
}
