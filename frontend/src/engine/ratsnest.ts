import { Graphics } from "pixi.js";
import type { FootprintMeta } from "../shared/protocol";
import type { CopperArc, Pad, Segment, Via } from "./bake";
import { localToWorld } from "./transform";

export interface RatsnestEdge {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  netId: number;
}

export interface RatsnestResult {
  edges: RatsnestEdge[];
  /** Net IDs with pads spanning more than one still-disconnected copper
   * cluster -- the "Incomplete nets" count a Layers-panel-style Ratsnest
   * control shows (mirrors real KiCad's own ratsnest semantics: a fully
   * routed net shows nothing). */
  incompleteNetIds: Set<number>;
}

export type RatsnestMode = "all" | "selected" | "off";

/** Two points closer than this (board mm) are treated as the same physical
 * connection point. Coincidence is the only link between a pad center and
 * a trace/arc endpoint or via center -- none of them carry a shared
 * identity, only position (the same "recomputed from live geometry, no
 * cached identity" discipline hittest.ts's own doc comment describes for
 * footprint bboxes) -- so this has to be a tolerance, not an exact ===.
 * 0.01mm safely absorbs float64 round-trip noise while staying far
 * below any real, intentionally-separate pad spacing. */
const COINCIDENCE_EPS_MM = 0.01;

class UnionFind {
  private readonly parent: number[];

  constructor(size: number) {
    this.parent = Array.from({ length: size }, (_, i) => i);
  }

  find(i: number): number {
    while (this.parent[i] !== i) {
      this.parent[i] = this.parent[this.parent[i]];
      i = this.parent[i];
    }
    return i;
  }

  union(a: number, b: number): void {
    const ra = this.find(a);
    const rb = this.find(b);
    if (ra !== rb) this.parent[ra] = rb;
  }
}

interface Point {
  x: number;
  y: number;
}

function dist(a: Point, b: Point): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

/**
 * Computed client-side from data already present in BOARD_LOAD_META and
 * the traces/vias/arcs buffers -- no schematic/netlist dependency, no new
 * wire protocol (docs/architecture/frontend-rendering-and-ui.md's "The
 * coppertop redesign": "connect same-net pads with a straight line... a
 * rendering-only addition").
 *
 * Per net: every pad center, every trace/arc endpoint, and every via
 * center is a point; a union-find groups points into clusters, unioning
 * (a) a segment/arc's own two endpoints directly, and (b) any two points
 * within COINCIDENCE_EPS_MM of each other (a pad under a trace end, a via
 * under a trace end, etc.). A net whose pads land in more than one
 * cluster is "incomplete" -- ratsnest edges bridge clusters via a minimum
 * spanning tree over the *nearest real pad pair* between each pair of
 * clusters (not cluster centroids), so a line always starts and ends on
 * an actual pad, the same as real KiCad.
 *
 * Disclosed gap: zone fills are not consulted for connectivity. A zone
 * pour genuinely connects any same-net pad it touches in real KiCad, but
 * testing that here would mean a point-in-polygon check against the
 * large-board zone fill geometry (100k+ vertices) on
 * every rebake -- the same cost the zone layer itself deliberately avoids
 * by only ever building once per BOARD_LOAD, not on every move (rebake()'s
 * own "zoneLayer ... simply re-attached" comment). A net that's fully
 * connected only via a zone will show as incomplete here.
 */
export function computeRatsnest(
  footprints: FootprintMeta[],
  pads: Pad[],
  segments: Segment[],
  arcs: CopperArc[],
  vias: Via[],
  nets: Record<string, string>,
  mode: RatsnestMode,
  highlightedNetId?: number | null,
): RatsnestResult {
  const edges: RatsnestEdge[] = [];
  const incompleteNetIds = new Set<number>();

  // Every named net is always walked so "Incomplete nets" stays a true
  // whole-board count -- mode only gates which nets' edges actually get
  // pushed below, not which nets are even considered. Turning the display
  // off (or filtering to one net) is a rendering choice; it shouldn't make
  // an otherwise-unrouted net quietly read as "0 incomplete."
  const netIds = Object.entries(nets)
    .filter(([, name]) => name)
    .map(([id]) => Number(id));

  for (const netId of netIds) {
    const points: Point[] = [];
    const padPointIdx: number[] = [];
    const directEdges: [number, number][] = [];

    for (const fp of footprints) {
      const [start, end] = fp.pad_range;
      for (let i = start; i < end && i < pads.length; i++) {
        const pad = pads[i];
        if (pad.netId !== netId) continue;
        const world = localToWorld(fp, { x: pad.localX, y: pad.localY });
        padPointIdx.push(points.length);
        points.push(world);
      }
    }
    if (padPointIdx.length <= 1) continue; // 0 or 1 pad -- nothing to bridge

    for (const seg of segments) {
      if (seg.netId !== netId) continue;
      const a = points.length;
      points.push({ x: seg.x1, y: seg.y1 });
      points.push({ x: seg.x2, y: seg.y2 });
      directEdges.push([a, a + 1]);
    }
    for (const arc of arcs) {
      if (arc.netId !== netId) continue;
      const a = points.length;
      points.push({ x: arc.x1, y: arc.y1 });
      points.push({ x: arc.x2, y: arc.y2 });
      directEdges.push([a, a + 1]);
    }
    for (const via of vias) {
      if (via.netId !== netId) continue;
      points.push({ x: via.x, y: via.y });
    }

    const uf = new UnionFind(points.length);
    for (const [a, b] of directEdges) uf.union(a, b);
    // O(n^2) coincidence pass -- fine at per-net point counts (pads plus
    // trace/arc/via geometry on one net), never remotely close to the
    // whole-board counts the spatial grid in hittest.ts exists to avoid.
    for (let i = 0; i < points.length; i++) {
      for (let j = i + 1; j < points.length; j++) {
        if (dist(points[i], points[j]) < COINCIDENCE_EPS_MM) uf.union(i, j);
      }
    }

    const clusters = new Map<number, number[]>(); // root -> pad point indices
    for (const p of padPointIdx) {
      const root = uf.find(p);
      const bucket = clusters.get(root);
      if (bucket) bucket.push(p);
      else clusters.set(root, [p]);
    }
    if (clusters.size <= 1) continue; // fully connected already

    incompleteNetIds.add(netId);
    const shouldDraw = mode === "all" || (mode === "selected" && netId === highlightedNetId);
    if (shouldDraw) edges.push(...minimumSpanningTreeEdges(Array.from(clusters.values()), points, netId));
  }

  return { edges, incompleteNetIds };
}

/**
 * Prim's algorithm over cluster-to-cluster distance, where the distance
 * between two clusters is the distance between their closest real pad
 * pair (not a centroid) -- so every emitted edge starts and ends on an
 * actual pad. O(k^2 * m^2) in cluster count k and pads-per-cluster m,
 * both small per net.
 */
function minimumSpanningTreeEdges(clusters: number[][], points: Point[], netId: number): RatsnestEdge[] {
  const k = clusters.length;
  // nearest[i][j] = { dist, pi, pj } -- the closest pad-point pair between cluster i and cluster j
  const nearest: { dist: number; pi: number; pj: number }[][] = Array.from({ length: k }, () =>
    new Array(k).fill(null),
  );
  for (let i = 0; i < k; i++) {
    for (let j = i + 1; j < k; j++) {
      let best = { dist: Infinity, pi: -1, pj: -1 };
      for (const pi of clusters[i]) {
        for (const pj of clusters[j]) {
          const d = dist(points[pi], points[pj]);
          if (d < best.dist) best = { dist: d, pi, pj };
        }
      }
      nearest[i][j] = best;
      nearest[j][i] = best;
    }
  }

  const inTree = new Array(k).fill(false);
  const bestEdgeToTree: ({ dist: number; pi: number; pj: number } | null)[] = new Array(k).fill(null);
  inTree[0] = true;
  for (let j = 1; j < k; j++) bestEdgeToTree[j] = nearest[0][j];

  const edges: RatsnestEdge[] = [];
  for (let step = 1; step < k; step++) {
    let chosen = -1;
    for (let j = 0; j < k; j++) {
      if (inTree[j]) continue;
      const cand = bestEdgeToTree[j];
      if (cand && (chosen === -1 || cand.dist < bestEdgeToTree[chosen]!.dist)) chosen = j;
    }
    if (chosen === -1) break;
    const edge = bestEdgeToTree[chosen]!;
    edges.push({ x1: points[edge.pi].x, y1: points[edge.pi].y, x2: points[edge.pj].x, y2: points[edge.pj].y, netId });
    inTree[chosen] = true;
    for (let j = 0; j < k; j++) {
      if (inTree[j]) continue;
      const cand = nearest[chosen][j];
      if (!bestEdgeToTree[j] || cand.dist < bestEdgeToTree[j]!.dist) bestEdgeToTree[j] = cand;
    }
  }
  return edges;
}

/** LAYER_RATSNEST, KiCad's own default theme (common/settings/
 * builtin_color_themes.h's s_defaultTheme -- the CSS_COLOR block, not the
 * legacy COLOR4D "Classic" one further down; same disambiguation
 * theme.ts's own header comment makes for every other color here):
 * rgb(0, 248, 255), alpha 0.35. Deliberately not added to theme.ts's
 * KICAD_THEME export -- ratsnest is this module's only consumer. */
const RATSNEST_COLOR = 0x00f8ff;
const RATSNEST_ALPHA = 0.35;

export function bakeRatsnest(edges: RatsnestEdge[], highlightedNetId?: number | null): Graphics {
  const g = new Graphics();
  for (const e of edges) {
    const alpha = highlightedNetId == null || e.netId === highlightedNetId ? RATSNEST_ALPHA : RATSNEST_ALPHA * 0.3;
    g.moveTo(e.x1, e.y1).lineTo(e.x2, e.y2).stroke({ width: 0, color: RATSNEST_COLOR, alpha, pixelLine: true });
  }
  return g;
}
