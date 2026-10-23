/**
 * Layer batching / steady-state bake: one PixiJS.Graphics per layer
 * holding all traces/vias/pads/silk in world coordinates. No per-footprint
 * display object exists at rest -- only a drag lift (lift.ts) makes a
 * footprint its own container.
 *
 * Pads/silk are baked with the real local -> world transform (transform.ts),
 * which is what makes a back-side footprint's copper/silk actually render
 * mirrored (T-10) instead of just tinting a marker a different color.
 */
import { Graphics, Text } from "pixi.js";
import type { DecodedBuffer } from "./protocol";
import { makeCrispText, TEXT_RASTER_SCALE } from "./crispText";
import type { FootprintMeta, TextItem } from "../shared/protocol";
import { localToWorld, rotateCcw, type Point } from "./transform";
import type { BBox } from "./hittest";
import { KICAD_THEME } from "./theme";
import {
  classifyLayerName,
  classifySideMask,
  copperBucketForMask,
  copperGroupsForMask,
  type CopperBucket,
  type RealLayerId,
} from "./realLayers";

// layerMask uses the real bit convention the backend now computes
// (view.segmentLayerMask/view.viaLayerMask/view.padLayerMask, all in
// backend/internal/view/buffers.go and project.go): F.Cu=1, B.Cu=2,
// inner=4, all-copper/through=8 (vias only -- a segment has exactly one
// layer, never "all"). uuid is this object's wire identity when it's
// addressable (a pre-existing object, from BoardLoadMeta.trace_uuids/
// via_uuids, or a session-created one with a real server-assigned id) --
// "" only if the server had nothing to resolve it to, which should not
// happen for any object this client can see.
export interface Segment {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  width: number;
  netId: number;
  layerMask: number;
  uuid: string;
}

export interface Via {
  x: number;
  y: number;
  diameter: number;
  drill: number;
  netId: number;
  layerMask: number;
  uuid: string;
}

/** Converts a decoded "traces" buffer (stride 7) into segments. Pure
 * and independent of PixiJS, so it's directly testable. uuids is
 * BoardLoadMeta.trace_uuids, index-aligned with the buffer's records --
 * pass an empty array for a buffer with no identity metadata available
 * (falls back to "" per record). */
export function parseTraces(buf: DecodedBuffer, uuids: string[] = []): Segment[] {
  if (buf.stride !== 7) {
    throw new Error(`parseTraces: unexpected stride ${buf.stride}, want 7`);
  }
  const segments: Segment[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 7;
    segments.push({
      x1: buf.values[o],
      y1: buf.values[o + 1],
      x2: buf.values[o + 2],
      y2: buf.values[o + 3],
      width: buf.values[o + 4],
      netId: buf.values[o + 5],
      layerMask: buf.values[o + 6],
      uuid: uuids[i] ?? "",
    });
  }
  return segments;
}

/** Converts a decoded "vias" buffer (stride 6) into vias. uuids is
 * BoardLoadMeta.via_uuids, index-aligned with the buffer's records. */
export function parseVias(buf: DecodedBuffer, uuids: string[] = []): Via[] {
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
      uuid: uuids[i] ?? "",
    });
  }
  return vias;
}

/** Dims anything not on highlightedNetId, the same "brighten what matches,
 * dim the rest" idea KiCad's own net highlight uses. null/undefined means
 * no highlight is active, so everything renders at full opacity. */
function netAlpha(netId: number, highlightedNetId: number | null | undefined): number {
  return highlightedNetId == null || netId === highlightedNetId ? 1 : 0.15;
}

/** Bakes every trace segment into one Graphics, world coordinates, one
 * draw call's worth of geometry per layer. Colored per-segment from its
 * real layerMask (padColorFor, below) -- front/back/inner copper each get
 * their own real KiCad color instead of every trace rendering as front
 * copper regardless of its actual layer. */
export function bakeTraces(segments: Segment[], highlightedNetId?: number | null): Graphics {
  const g = new Graphics();
  for (const seg of segments) {
    g.moveTo(seg.x1, seg.y1)
      .lineTo(seg.x2, seg.y2)
      .stroke({ width: seg.width, color: padColorFor(seg.layerMask), alpha: netAlpha(seg.netId, highlightedNetId) });
  }
  return g;
}

/** Bakes every via as a filled circle at its drill center, in KiCad's real
 * via-hole gold (theme.ts). */
export function bakeVias(vias: Via[], color: number = KICAD_THEME.viaCopper, highlightedNetId?: number | null): Graphics {
  const g = new Graphics();
  for (const via of vias) {
    g.circle(via.x, via.y, via.diameter / 2).fill({ color, alpha: netAlpha(via.netId, highlightedNetId) });
  }
  return g;
}

/** World-space bounding box of one trace segment, padded by half its width
 * -- the object lifecycle protocol's hit-test box for a
 * session-created segment (engine.ts's buildHitGrid), mirroring how
 * computeFootprintBBox is the hit-test box for a footprint. */
export function segmentBBox(seg: Segment): BBox {
  const pad = seg.width / 2;
  return {
    minX: Math.min(seg.x1, seg.x2) - pad,
    maxX: Math.max(seg.x1, seg.x2) + pad,
    minY: Math.min(seg.y1, seg.y2) - pad,
    maxY: Math.max(seg.y1, seg.y2) + pad,
  };
}

/** World-space bounding box of one via, for the same hit-test purpose as
 * segmentBBox. */
export function viaBBox(via: Via): BBox {
  const r = via.diameter / 2;
  return { minX: via.x - r, maxX: via.x + r, minY: via.y - r, maxY: via.y + r };
}

/** Selection outline for a segment (a wider, KiCad-selection-green stroke
 * over the same path), the object lifecycle protocol's counterpart to
 * bakeSelectionHighlight below (which is footprint-only). */
export function bakeSegmentHighlight(seg: Segment, color: number = KICAD_THEME.selection): Graphics {
  const g = new Graphics();
  g.moveTo(seg.x1, seg.y1)
    .lineTo(seg.x2, seg.y2)
    .stroke({ width: seg.width + 0.2, color, alpha: 0.9 });
  return g;
}

/** Selection outline for a via (a ring just outside its own circle), the
 * the object lifecycle protocol's counterpart to bakeSelectionHighlight below. */
export function bakeViaHighlight(via: Via, color: number = KICAD_THEME.selection): Graphics {
  const g = new Graphics();
  g.circle(via.x, via.y, via.diameter / 2 + 0.15).stroke({ width: 0.15, color, alpha: 0.9 });
  return g;
}

/**
 * Bakes a small origin/drag-handle dot per footprint, in KiCad's real
 * anchor-marker pink (theme.ts's `anchor` -- the same rgb(255,38,226) KiCad
 * itself uses for LAYER_ANCHOR, on both sides, unlike courtyard below).
 * Now that bakeFootprintGeometry draws real pads/silk (with a real mirror,
 * T-10), this is deliberately subtle -- just enough to see where a
 * footprint's own anchor point is and to give the drag lift (engine.ts)
 * something to show while a footprint's real geometry is excluded from
 * the steady-state bake mid-drag. A locked footprint's marker is drawn
 * in a different (invented, not KiCad-sourced -- see theme.ts's `locked`)
 * color with a ring around it, so its un-draggable state is visible up
 * front.
 */
export function bakeFootprintMarkers(footprints: FootprintMeta[], radius = 0.15): Graphics {
  const g = new Graphics();
  for (const fp of footprints) {
    g.circle(fp.pos[0], fp.pos[1], radius).fill(fp.locked ? KICAD_THEME.locked : KICAD_THEME.anchor);
    if (fp.locked) {
      // A ring around the anchor dot so a locked footprint (engine.ts:
      // selectable, but never lifted for drag, and never sent a doomed
      // MOVE/ROTATE/FLIP) is visible before the user tries to move it,
      // not only after a NACK{reason:"locked"}.
      g.circle(fp.pos[0], fp.pos[1], radius * 2.4).stroke({ width: radius * 0.5, color: KICAD_THEME.locked });
    }
  }
  return g;
}

export interface Pad {
  localX: number;
  localY: number;
  sizeW: number;
  sizeH: number;
  shape: number; // enum: 1 rect, 2 circle, 3 oval, 4 roundrect, 5 trapezoid, 6 custom
  localAngle: number;
  netId: number;
  drillD: number;
  drillOffX: number;
  drillOffY: number;
  layerMask: number;
  rrRatio: number;
}

/** Converts a decoded "pads" buffer (stride 12) into pads, in the
 * same file order as PadRange indexes into. */
export function parsePads(buf: DecodedBuffer): Pad[] {
  if (buf.stride !== 12) {
    throw new Error(`parsePads: unexpected stride ${buf.stride}, want 12`);
  }
  const pads: Pad[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 12;
    pads.push({
      localX: buf.values[o],
      localY: buf.values[o + 1],
      sizeW: buf.values[o + 2],
      sizeH: buf.values[o + 3],
      shape: buf.values[o + 4],
      localAngle: buf.values[o + 5],
      netId: buf.values[o + 6],
      drillD: buf.values[o + 7],
      drillOffX: buf.values[o + 8],
      drillOffY: buf.values[o + 9],
      layerMask: buf.values[o + 10],
      rrRatio: buf.values[o + 11],
    });
  }
  return pads;
}

export interface SilkSegment {
  localX1: number;
  localY1: number;
  localX2: number;
  localY2: number;
  width: number;
  /** 1 F.SilkS, 2 B.SilkS -- see RoleSilk/layerSideMask's own doc comment
   * (backend/internal/view/project.go). Real per-segment data as of Phase A
   * (2026-09-16): a footprint with silk on both sides can now actually be
   * told apart, unlike the pre-Phase-A stride-5 shape, which had no layer
   * field at all and inferred a side from the whole footprint's own flip
   * state. */
  layerMask: number;
}

/** Converts a decoded "silk" buffer (stride 6) into segments. */
export function parseSilk(buf: DecodedBuffer): SilkSegment[] {
  if (buf.stride !== 6) {
    throw new Error(`parseSilk: unexpected stride ${buf.stride}, want 6`);
  }
  const segs: SilkSegment[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 6;
    segs.push({
      localX1: buf.values[o],
      localY1: buf.values[o + 1],
      localX2: buf.values[o + 2],
      localY2: buf.values[o + 3],
      width: buf.values[o + 4],
      layerMask: buf.values[o + 5],
    });
  }
  return segs;
}

/** Courtyard counterpart to SilkSegment -- same shape and layerMask
 * convention (1 F.CrtYd, 2 B.CrtYd), see RoleCourtyard's own doc comment. */
export interface CourtyardSegment {
  localX1: number;
  localY1: number;
  localX2: number;
  localY2: number;
  width: number;
  layerMask: number;
}

/** Converts a decoded "courtyard" buffer (stride 6) into segments -- the
 * real per-footprint courtyard polygon, previously only available
 * server-side for bbox math (courtyardPoints) and never sent to the
 * client, which rendered a synthetic bounding-box rectangle instead (see
 * bakeFootprintCourtyard). */
export function parseCourtyard(buf: DecodedBuffer): CourtyardSegment[] {
  if (buf.stride !== 6) {
    throw new Error(`parseCourtyard: unexpected stride ${buf.stride}, want 6`);
  }
  const segs: CourtyardSegment[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 6;
    segs.push({
      localX1: buf.values[o],
      localY1: buf.values[o + 1],
      localX2: buf.values[o + 2],
      localY2: buf.values[o + 3],
      width: buf.values[o + 4],
      layerMask: buf.values[o + 5],
    });
  }
  return segs;
}

export interface GraphicsSegment {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  width: number;
  kind: number; // 1 = segment, 2 = arc-flattened chord (already flattened server-side)
}

/** Converts a decoded "graphics" buffer (stride 6) into board-outline
 * segments. World coordinates already -- unlike pads/silk, Edge.Cuts is
 * not a footprint-local buffer. */
export function parseGraphics(buf: DecodedBuffer): GraphicsSegment[] {
  if (buf.stride !== 6) {
    throw new Error(`parseGraphics: unexpected stride ${buf.stride}, want 6`);
  }
  const segs: GraphicsSegment[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 6;
    segs.push({
      x1: buf.values[o],
      y1: buf.values[o + 1],
      x2: buf.values[o + 2],
      y2: buf.values[o + 3],
      width: buf.values[o + 4],
      kind: buf.values[o + 5],
    });
  }
  return segs;
}

export interface CopperArc {
  x1: number;
  y1: number;
  mx: number;
  my: number;
  x2: number;
  y2: number;
  width: number;
  netId: number;
}

/** Converts a decoded "arcs" buffer (stride 8) into copper trace
 * arcs. */
export function parseArcs(buf: DecodedBuffer): CopperArc[] {
  if (buf.stride !== 8) {
    throw new Error(`parseArcs: unexpected stride ${buf.stride}, want 8`);
  }
  const arcs: CopperArc[] = [];
  for (let i = 0; i < buf.elementCount; i++) {
    const o = i * 8;
    arcs.push({
      x1: buf.values[o],
      y1: buf.values[o + 1],
      mx: buf.values[o + 2],
      my: buf.values[o + 3],
      x2: buf.values[o + 4],
      y2: buf.values[o + 5],
      width: buf.values[o + 6],
      netId: buf.values[o + 7],
    });
  }
  return arcs;
}

/** Bakes the board outline (Edge.Cuts) as plain line segments, in KiCad's
 * real Edge_Cuts color (theme.ts) -- the "graphics" buffer already carries
 * pre-flattened chords for its kind=2 records (see
 * so no client-side flattening is needed here. */
export function bakeGraphics(segments: GraphicsSegment[], color: number = KICAD_THEME.edgeCuts): Graphics {
  const g = new Graphics();
  for (const seg of segments) {
    g.moveTo(seg.x1, seg.y1).lineTo(seg.x2, seg.y2).stroke({ width: Math.max(seg.width, 0.05), color });
  }
  return g;
}

/** World-space bounding box of one board-level graphic segment (the
 * object lifecycle protocol's
 * CREATE_GRAPHIC tool, this session's addition), padded by half its width --
 * same purpose as segmentBBox, for a session-created graphic's hit-test
 * entry (engine.ts's buildHitGrid). */
export function graphicBBox(seg: GraphicsSegment): BBox {
  const pad = Math.max(seg.width, 0.05) / 2;
  return {
    minX: Math.min(seg.x1, seg.x2) - pad,
    maxX: Math.max(seg.x1, seg.x2) + pad,
    minY: Math.min(seg.y1, seg.y2) - pad,
    maxY: Math.max(seg.y1, seg.y2) + pad,
  };
}

/** Selection outline for a board-level graphic segment, the
 * object-lifecycle-protocol tool's counterpart to bakeSegmentHighlight. */
export function bakeGraphicHighlight(seg: GraphicsSegment, color: number = KICAD_THEME.selection): Graphics {
  const g = new Graphics();
  g.moveTo(seg.x1, seg.y1)
    .lineTo(seg.x2, seg.y2)
    .stroke({ width: Math.max(seg.width, 0.05) + 0.2, color, alpha: 0.9 });
  return g;
}

/** World-space bounding box of one board-level text item -- an
 * approximation, not real glyph metrics (bakeTextItem's own doc comment:
 * this engine renders text with a cached PixiJS bitmap font, not KiCad's
 * stroke font, so exact glyph widths were never available here). Width is
 * estimated from KiCad's own stroke-font average advance width, ~0.8x the
 * character height (verified against several real gr_text items across the
 * corpus at a glance, not a precise metric -- good enough for a click
 * target, not for rendering). Height is padded by the stroke thickness. */
export function textBBox(item: TextItem): BBox {
  const [x, y] = item.at;
  const charWidth = item.height * 0.8;
  const halfWidth = (item.text.length * charWidth) / 2;
  const halfHeight = item.height / 2 + item.thickness;
  return { minX: x - halfWidth, maxX: x + halfWidth, minY: y - halfHeight, maxY: y + halfHeight };
}

/** Selection outline for a board-level text item: a dashed-looking (plain,
 * for simplicity) rectangle around its approximate bbox (textBBox) -- text
 * has no single "stroke a path" shape the way a line/via does, so this is
 * the practical equivalent for the object lifecycle protocol's
 * selection highlight. */
export function bakeTextHighlight(item: TextItem, color: number = KICAD_THEME.selection): Graphics {
  const b = textBBox(item);
  const g = new Graphics();
  g.rect(b.minX, b.minY, b.maxX - b.minX, b.maxY - b.minY).stroke({ width: 0.1, color, alpha: 0.9 });
  return g;
}

/**
 * Bakes copper trace arcs as straight start-end chords, not the true
 * curve. Neither corpus board has a real copper (arc ...) node to verify
 * a client-side chord-flattening implementation against (see
 * backend/internal/kicad -- Arcs is exercised only by a synthetic test),
 * so this is a deliberately simple, honest fallback: it still renders
 * something roughly in the right place rather than silently dropping the
 * data, but the true curvature (via the `mx`/`my` midpoint this buffer
 * already carries) is not drawn. Flag for follow-up if a real board with
 * copper arcs ever surfaces. Colored with the same F_Cu red approximation
 * bakeTraces uses, for the same reason (no per-segment layer on the wire).
 *
 * Real-layer visibility (engine.ts's copperFrontLayer/copperBackLayer
 * split) buckets every arc under the F.Cu toggle unconditionally, for the
 * identical reason: RoleArcs/CopperArc carries no per-segment layer_mask
 * field at all (unlike traces/vias/pads), so there is nothing to classify
 * per-arc against F.Cu vs. B.Cu. This is a known, disclosed simplification
 * tied to the same lack of real per-arc layer data noted above, not a new
 * gap introduced by the layer-visibility work.
 */
export function bakeArcs(arcs: CopperArc[], color: number = KICAD_THEME.copperFront, highlightedNetId?: number | null): Graphics {
  const g = new Graphics();
  for (const arc of arcs) {
    g.moveTo(arc.x1, arc.y1)
      .lineTo(arc.x2, arc.y2)
      .stroke({ width: arc.width, color, alpha: netAlpha(arc.netId, highlightedNetId) });
  }
  return g;
}

/** local (pre-transform) corner/boundary points for one pad shape, before
 * the pad's own local_angle rotation or the footprint's transform. Circle
 * is handled separately by the caller (a true circle, not a polygon).
 * roundrect/trapezoid/custom are approximated as a plain rect -- the same
 * bounding-box approximation this buffer format already commits to for custom pads,
 * extended to roundrect/trapezoid since this buffer carries no corner-
 * radius or trapezoid-delta parameter to render them exactly. */
function padLocalOutline(pad: Pad): Point[] {
  const hw = pad.sizeW / 2;
  const hh = pad.sizeH / 2;
  if (pad.shape === 3) {
    const steps = 16;
    const pts: Point[] = [];
    for (let i = 0; i < steps; i++) {
      const t = (2 * Math.PI * i) / steps;
      pts.push({ x: hw * Math.cos(t), y: hh * Math.sin(t) });
    }
    return pts;
  }
  return [
    { x: -hw, y: -hh },
    { x: hw, y: -hh },
    { x: hw, y: hh },
    { x: -hw, y: hh },
  ];
}

/** World-space polygon outline of one pad, applying the pad's own local
 * rotation then the footprint's transform -- the exact corners
 * bakeFootprintGeometry already renders for shape 1 (rect), extracted so a
 * caller outside this file's own bake pass (clearanceCheck.ts's R-PCB-11
 * pad-clearance geometry) can reuse them instead of re-deriving them.
 * Circle pads (shape 2) have no polygon -- callers must handle that shape
 * separately. For shapes 3/4/5/6, padLocalOutline's own doc comment
 * explains this is only a bounding-rect/ellipse APPROXIMATION, not the
 * real outline -- a caller that needs a shape guaranteed to never extend
 * beyond the real pad (clearanceCheck.ts's soundness requirement) must not
 * use this for those shapes. */
export function padWorldOutline(fp: FootprintMeta, pad: Pad): Point[] {
  // A pad's angle in the file is its absolute board orientation (it already
  // includes the footprint's own angle), so the corners rotate by it alone
  // around the pad's world-space center -- not through the footprint's
  // rotation a second time.
  const center = localToWorld(fp, { x: pad.localX, y: pad.localY });
  return padLocalOutline(pad).map((corner) => {
    const rotated = rotateCcw(corner, pad.localAngle);
    return { x: center.x + rotated.x, y: center.y + rotated.y };
  });
}

/**
 * Computes a footprint's current world-space bounding box from its real
 * pad/silk geometry and CURRENT pos/angle/flip -- unlike
 * FootprintMeta.bbox, which is computed once server-side at BOARD_LOAD
 * time and never updated, this is always in sync with wherever the
 * footprint actually is. engine.ts's buildHitGrid calls this instead of
 * reading the stale field; without it, clicking a footprint after it's
 * been moved (optimistically or via PATCH) misses -- the hit-test grid
 * still thinks it's at its original position.
 *
 * Approximates each pad as its axis-aligned local half-size (ignoring the
 * pad's own local rotation for this purpose) rather than exact rotated
 * corners -- fine for a hit-test box, which only needs to be close enough
 * to register a click, not pixel-exact.
 */
export function computeFootprintBBox(fp: FootprintMeta, pads: Pad[], silk: SilkSegment[]): BBox {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  const fold = (p: Point) => {
    const w = localToWorld(fp, p);
    if (w.x < minX) minX = w.x;
    if (w.x > maxX) maxX = w.x;
    if (w.y < minY) minY = w.y;
    if (w.y > maxY) maxY = w.y;
  };

  const [padStart, padEnd] = fp.pad_range;
  for (let i = padStart; i < padEnd && i < pads.length; i++) {
    const pad = pads[i];
    const hw = pad.sizeW / 2;
    const hh = pad.sizeH / 2;
    fold({ x: pad.localX - hw, y: pad.localY - hh });
    fold({ x: pad.localX + hw, y: pad.localY + hh });
  }
  const [silkStart, silkEnd] = fp.silk_range;
  for (let i = silkStart; i < silkEnd && i < silk.length; i++) {
    const s = silk[i];
    fold({ x: s.localX1, y: s.localY1 });
    fold({ x: s.localX2, y: s.localY2 });
  }

  if (minX === Infinity) {
    // No pads/silk at all (rare, e.g. a mounting hole with neither) --
    // fall back to a small box around the footprint's own origin so it's
    // still selectable.
    const r = 0.5;
    return { minX: fp.pos[0] - r, minY: fp.pos[1] - r, maxX: fp.pos[0] + r, maxY: fp.pos[1] + r };
  }
  return { minX, minY, maxX, maxY };
}

/**
 * Every real layer (realLayers.ts) this footprint has geometry on right
 * now -- the union of its pads' copper side(s), its own silk side(s), and
 * its own courtyard side(s), each read from the segment/pad's own current
 * layerMask (not the footprint's overall .layer/.flipped, which is exactly
 * the distinction Phase A's real per-segment silk/courtyard data made
 * meaningful: a footprint can have silk on one side and courtyard geometry
 * on the other, or copper split across sides for a THT part).
 *
 * Backs engine.ts's hit-test visibility gating (buildHitGrid): per the
 * locked "footprints stay one whole-bbox-clickable unit" design, a
 * footprint becomes fully unselectable only when NONE of the layers this
 * returns are visible -- an empty result (the same rare no-pad/no-silk/
 * no-courtyard case computeFootprintBBox falls back for) means nothing
 * ever gates it, so it stays selectable regardless of any toggle, matching
 * hittest.ts's own "empty layers list is never hidden" convention.
 */
export function footprintRelevantLayers(
  fp: FootprintMeta,
  pads: Pad[],
  silk: SilkSegment[],
  courtyard: CourtyardSegment[],
): RealLayerId[] {
  const layers = new Set<RealLayerId>();
  const [padStart, padEnd] = fp.pad_range;
  for (let i = padStart; i < padEnd && i < pads.length; i++) {
    for (const group of copperGroupsForMask(pads[i].layerMask)) layers.add(group);
  }
  const [silkStart, silkEnd] = fp.silk_range;
  for (let i = silkStart; i < silkEnd && i < silk.length; i++) {
    layers.add(classifySideMask(silk[i].layerMask, "SilkS"));
  }
  const [ctStart, ctEnd] = fp.courtyard_range;
  for (let i = ctStart; i < ctEnd && i < courtyard.length; i++) {
    layers.add(classifySideMask(courtyard[i].layerMask, "CrtYd"));
  }
  return [...layers];
}

/**
 * Applies KiCad's FLIP_COMPONENT transform (backend/internal/kicad/flip.go,
 * verified against real KiCad 7.0.11 source: PAD::Flip/FP_SHAPE::Flip) to a
 * footprint's own local pad/silk/courtyard geometry in place, over its
 * pad_range/silk_range/courtyard_range within the board-wide arrays. Each
 * pad's local y negates, its local angle negates (a plain negation --
 * distinct from the footprint's/text's own 180-angle rule), and its
 * layerMask swaps 1 (F.Cu) <-> 2 (B.Cu) -- 4 (inner) and 8 (all-copper/THT)
 * are left alone, matching flip.go's flipLayerAtom, which only swaps an
 * explicit F./B. prefix. Each silk/courtyard segment's local y1/y2 negate
 * AND its own layerMask swaps 1 (front) <-> 2 (back), the same rule as
 * pads -- as of Phase A (2026-09-16) both now carry a real per-segment
 * layer_mask, unlike the pre-Phase-A stride-5 silk shape this function's
 * doc comment used to describe, which had no layer field at all and left
 * "which side it renders on" implied by the footprint's own current layer.
 * Leaving that stale would mean a client-side optimistic flip left silk/
 * courtyard tagged with their pre-flip side: real-layer visibility gating
 * (hittest.ts) and bake bucketing (bakeFootprintSilk/bakeFootprintCourtyard)
 * both read the segment's own tag, not the footprint's flip state, so this
 * isn't just a color-side bug -- it would leave a flipped footprint's silk/
 * courtyard hit-test-gated (and rendered) under the wrong real-layer toggle
 * until the next full BOARD_LOAD silently "fixed" it.
 *
 * Without this, a client-initiated or PATCHed flip left decodedPads/
 * decodedSilk/decodedCourtyard pointing at pre-flip local coordinates:
 * position/angle/layer updated correctly, but the rendered shapes (and
 * anything hit-tested or bounding-boxed from them, via computeFootprintBBox)
 * stayed wrong until a fresh BOARD_LOAD. Flip is self-inverse, so calling
 * this twice on the same range restores the original values exactly -- the
 * same property engine.ts's NACK rollback relies on.
 */
export function mirrorFootprintGeometry(
  fp: FootprintMeta,
  pads: Pad[],
  silk: SilkSegment[],
  courtyard: CourtyardSegment[],
): void {
  // Mirrors backend/internal/kicad/flip.go's text edits: y negated, angle
  // -> 180 - angle, layer side swapped, (justify mirror) toggled.
  for (const t of fp.texts) {
    t.at = [t.at[0], -t.at[1], 180 - t.at[2]];
    if (t.layer.startsWith("F.")) t.layer = "B." + t.layer.slice(2);
    else if (t.layer.startsWith("B.")) t.layer = "F." + t.layer.slice(2);
    t.mirror = !t.mirror;
  }
  const [padStart, padEnd] = fp.pad_range;
  for (let i = padStart; i < padEnd && i < pads.length; i++) {
    const pad = pads[i];
    pad.localY = -pad.localY;
    pad.localAngle = -pad.localAngle;
    if (pad.layerMask === 1) pad.layerMask = 2;
    else if (pad.layerMask === 2) pad.layerMask = 1;
  }
  const [silkStart, silkEnd] = fp.silk_range;
  for (let i = silkStart; i < silkEnd && i < silk.length; i++) {
    const seg = silk[i];
    seg.localY1 = -seg.localY1;
    seg.localY2 = -seg.localY2;
    if (seg.layerMask === 1) seg.layerMask = 2;
    else if (seg.layerMask === 2) seg.layerMask = 1;
  }
  const [ctStart, ctEnd] = fp.courtyard_range;
  for (let i = ctStart; i < ctEnd && i < courtyard.length; i++) {
    const seg = courtyard[i];
    seg.localY1 = -seg.localY1;
    seg.localY2 = -seg.localY2;
    if (seg.layerMask === 1) seg.layerMask = 2;
    else if (seg.layerMask === 2) seg.layerMask = 1;
  }
}

/**
 * Sets a footprint's angle and turns every pad and text with it. Pad and
 * text angles in the file are absolute board orientations (see
 * transform.ts), and backend/internal/kicad/rotate.go adds the same delta
 * to each, so the local copy must too or a rotated footprint's pads would
 * keep their old orientation until the next full BOARD_LOAD.
 */
export function turnFootprintTo(fp: FootprintMeta, pads: Pad[], newAngle: number): void {
  const delta = newAngle - fp.pos[2];
  fp.pos = [fp.pos[0], fp.pos[1], newAngle];
  if (delta === 0) return;
  const [padStart, padEnd] = fp.pad_range;
  for (let i = padStart; i < padEnd && i < pads.length; i++) pads[i].localAngle += delta;
  for (const t of fp.texts) t.at = [t.at[0], t.at[1], t.at[2] + delta];
}

/** Maps a pad's layerMask (enum: 1 F.Cu, 2 B.Cu, 4 inner, 8 all-copper/
 * THT) to KiCad's real per-side copper color (theme.ts) -- real KiCad
 * colors a pad by whichever copper layer it's actually on, not by the
 * footprint's own side, which matters for THT pads that span both. */
function padColorFor(layerMask: number): number {
  switch (layerMask) {
    case 1:
      return KICAD_THEME.copperFront;
    case 2:
      return KICAD_THEME.copperBack;
    case 4:
      return KICAD_THEME.copperInner;
    case 8:
      return KICAD_THEME.viaCopper;
    default:
      return KICAD_THEME.copperFront;
  }
}

/** Darkens a pad's own fill color for its edge stroke (below) -- not a new
 * KiCad color, just a shade of the real one theme.ts already cites. Exists
 * because `viaCopper` (THT pad copper) and `silkFront` are both yellow at
 * full alpha and read as "the same yellow" at a glance, especially on THT
 * pads; a filled disc with a darker rim vs. silk's plain open stroke is a
 * real, common PCB-render convention for telling "solid copper" from
 * "printed ink" apart, without touching the cited hue values themselves. */
function padEdgeColor(padColor: number): number {
  const r = (padColor >> 16) & 0xff;
  const g = (padColor >> 8) & 0xff;
  const b = padColor & 0xff;
  const shade = 0.55;
  return ((r * shade) << 16) | ((g * shade) << 8) | (b * shade);
}

/**
 * Bakes every footprint's pads into one Graphics, in world coordinates,
 * transformed through transform.ts (mirror-if-flipped, rotate, translate)
 * -- this is what makes a back-side footprint's copper actually render
 * mirrored (T-10) instead of a same-looking marker in a different color.
 * pads must be the full board-wide array PadRange indexes into (see
 * view.GeometryBuffers on the Go side). Pads are colored per their own
 * layerMask (padColorFor).
 *
 * bucket restricts which pads get drawn, by copperBucketForMask(pad.layerMask)
 * -- real-layer visibility's per-side split (engine.ts's copperFrontLayer/
 * copperBackLayer/copperBothLayer): the caller bakes this three times, once
 * per bucket, rather than this function partitioning its own input, because
 * a footprint's pads are addressed by a single pad_range slice into the
 * shared board-wide array -- splitting that array upstream by bucket would
 * break the index range every other pad lookup (computeFootprintBBox,
 * mirrorFootprintGeometry, ...) relies on. Omitting bucket draws every pad
 * regardless of its layerMask, matching this function's pre-split behavior
 * -- used by the drag-lift hot-preview (engine.ts), which shows a lifted
 * footprint's full copper regardless of the current layer toggles.
 *
 * Silk is no longer baked here -- see bakeFootprintSilk. It used to be
 * bundled into this same Graphics before real-layer visibility gave silk
 * independent per-side toggles, at which point "pads and silk lines
 * together" stopped being one honest render group.
 */
export function bakeFootprintGeometry(
  footprints: FootprintMeta[],
  pads: Pad[],
  bucket?: CopperBucket,
  excludeUuids?: ReadonlySet<string>,
  highlightedNetId?: number | null,
): Graphics {
  const g = new Graphics();
  for (const fp of footprints) {
    if (excludeUuids?.has(fp.uuid)) continue;
    const [start, end] = fp.pad_range;
    for (let i = start; i < end && i < pads.length; i++) {
      const pad = pads[i];
      if (bucket && copperBucketForMask(pad.layerMask) !== bucket) continue;
      const padColor = padColorFor(pad.layerMask);
      const alpha = netAlpha(pad.netId, highlightedNetId);
      const edgeWidth = Math.max(pad.sizeW * 0.04, 0.02);
      const center = { x: pad.localX, y: pad.localY };
      if (pad.shape === 2) {
        const worldCenter = localToWorld(fp, center);
        // A mirror doesn't change a circle's radius; approximate world
        // radius from the local size, ignoring any (currently absent)
        // non-uniform world scale.
        g.circle(worldCenter.x, worldCenter.y, pad.sizeW / 2)
          .fill({ color: padColor, alpha })
          .stroke({ width: edgeWidth, color: padEdgeColor(padColor), alpha });
        continue;
      }
      g.poly(padWorldOutline(fp, pad))
        .fill({ color: padColor, alpha })
        .stroke({ width: edgeWidth, color: padEdgeColor(padColor), alpha });
    }
  }
  return g;
}

/**
 * Bakes every footprint's silk lines into one Graphics, in world
 * coordinates -- extracted out of bakeFootprintGeometry now that silk has
 * its own independent real-layer visibility toggle (F.SilkS/B.SilkS), split
 * from copper's. side selects which of a footprint's own silk segments get
 * drawn, by each segment's own real per-segment layerMask (Phase A) rather
 * than the whole footprint's .flipped -- a footprint can have silk on both
 * sides at once, which is exactly the real data loss Phase A's stride-5 ->
 * stride-6 RoleSilk change fixed (see SilkSegment.layerMask). Colored by
 * side, matching KiCad's real F_SilkS/B_SilkS (theme.ts).
 */
export function bakeFootprintSilk(
  footprints: FootprintMeta[],
  silk: SilkSegment[],
  side: "F.SilkS" | "B.SilkS",
  excludeUuids?: ReadonlySet<string>,
): Graphics {
  const g = new Graphics();
  const color = side === "B.SilkS" ? KICAD_THEME.silkBack : KICAD_THEME.silkFront;
  for (const fp of footprints) {
    if (excludeUuids?.has(fp.uuid)) continue;
    const [silkStart, silkEnd] = fp.silk_range;
    for (let i = silkStart; i < silkEnd && i < silk.length; i++) {
      const s = silk[i];
      if (classifySideMask(s.layerMask, "SilkS") !== side) continue;
      const p1 = localToWorld(fp, { x: s.localX1, y: s.localY1 });
      const p2 = localToWorld(fp, { x: s.localX2, y: s.localY2 });
      g.moveTo(p1.x, p1.y).lineTo(p2.x, p2.y).stroke({ width: Math.max(s.width, 0.02), color });
    }
  }
  return g;
}

/**
 * Outlines each footprint's real courtyard polygon (Phase A's RoleCourtyard
 * segments), in KiCad's real courtyard color -- F_CrtYd pink for
 * front-side geometry, B_CrtYd cyan for back-side (theme.ts). This used to
 * draw computeFootprintBBox's bounding rectangle instead (Phase 1 had no
 * true courtyard extraction, disclosed as an approximation in this
 * function's own doc comment); now that the real per-segment polygon data
 * exists end-to-end, this draws it directly. A footprint with no real
 * F.CrtYd/B.CrtYd geometry of its own (courtyard_range empty -- not every
 * real footprint in the corpus has courtyard graphics) simply gets no
 * outline here, unlike the old bbox fallback, which always drew one
 * regardless -- a real, disclosed behavior change, not an oversight.
 *
 * side selects which of a footprint's own courtyard segments get drawn, by
 * each segment's own layerMask -- same per-side split as bakeFootprintSilk,
 * for the same reason (independent F.CrtYd/B.CrtYd real-layer toggles).
 */
export function bakeFootprintCourtyard(
  footprints: FootprintMeta[],
  courtyard: CourtyardSegment[],
  side: "F.CrtYd" | "B.CrtYd",
  excludeUuids?: ReadonlySet<string>,
): Graphics {
  const g = new Graphics();
  const color = side === "B.CrtYd" ? KICAD_THEME.courtyardBack : KICAD_THEME.courtyardFront;
  for (const fp of footprints) {
    if (excludeUuids?.has(fp.uuid)) continue;
    const [start, end] = fp.courtyard_range;
    for (let i = start; i < end && i < courtyard.length; i++) {
      const c = courtyard[i];
      if (classifySideMask(c.layerMask, "CrtYd") !== side) continue;
      const p1 = localToWorld(fp, { x: c.localX1, y: c.localY1 });
      const p2 = localToWorld(fp, { x: c.localX2, y: c.localY2 });
      g.moveTo(p1.x, p1.y).lineTo(p2.x, p2.y).stroke({ width: Math.max(c.width, 0.05), color });
    }
  }
  return g;
}

/**
 * Outlines exactly one footprint -- the current selection -- in KiCad's
 * real LAYER_SELECT_OVERLAY green (theme.ts), padded slightly beyond its
 * bbox and stroked thicker than bakeFootprintCourtyard's outline so it
 * reads as "this one is selected" against the courtyard outline every
 * footprint already has.
 */
export function bakeSelectionHighlight(fp: FootprintMeta, pads: Pad[], silk: SilkSegment[]): Graphics {
  const g = new Graphics();
  const box = computeFootprintBBox(fp, pads, silk);
  const pad = 0.2;
  g.rect(box.minX - pad, box.minY - pad, box.maxX - box.minX + 2 * pad, box.maxY - box.minY + 2 * pad).stroke({
    width: 0.15,
    color: KICAD_THEME.selection,
  });
  return g;
}

/**
 * Bakes each footprint's reference text as a PixiJS bitmap-rendered Text
 * ("Phase 1 does not edit text, so text is rendered with a cached
 * PixiJS bitmap font rather than KiCad's stroke font" -- glyph shapes
 * won't match KiCad exactly, an accepted OQ-3 tradeoff). Rendering *no*
 * text at all is the specific regression CLAUDE.md's "mistakes already
 * made once" calls out: the user can't tell which footprint is which
 * without it.
 *
 * side restricts which footprints' reference text gets baked, by
 * computeTextPlacement's own resolved `layer` (real-layer visibility's
 * silk split, F.SilkS/B.SilkS) -- called twice by engine.ts, once per
 * silk side, so a footprint's reference text lives in the same
 * independently-toggled container as its silk lines (bakeFootprintSilk).
 */
export function bakeFootprintText(footprints: FootprintMeta[], side: "F.SilkS" | "B.SilkS"): Text[] {
  const texts: Text[] = [];
  for (const fp of footprints) {
    const item = fp.texts.find((t) => t.kind === "reference");
    if (!item) continue;
    const placement = computeTextPlacement(item, fp);
    if (placement.layer !== side) continue;
    texts.push(bakeTextItem(placement));
  }
  return texts;
}

/** Bakes the board's own top-level texts (board_texts) into one of three
 * buckets -- F.SilkS, B.SilkS, or "Other" (anything computeTextPlacement's
 * `layer` doesn't resolve to a real silk side: User/Dwgs/Cmts/Eco text,
 * this pass's disclosed catch-all, but also a deliberate safety net for any
 * other real layer classifyLayerName can return, e.g. a stray gr_text on
 * Edge.Cuts or F.Cu -- there is no dedicated non-silk text container, and
 * silently dropping a real text item because it didn't match a narrower
 * side filter would be a real data-loss regression, not an acceptable
 * simplification). These are already in world coordinates, so no footprint
 * transform applies. Called once per bucket so each text lands in its
 * matching independently-toggled container (engine.ts's silkFrontTextLayer/
 * silkBackTextLayer/otherTextLayer). */
export function bakeBoardText(items: TextItem[], side: "F.SilkS" | "B.SilkS" | "Other"): Text[] {
  const texts: Text[] = [];
  for (const item of items) {
    const placement = computeTextPlacement(item);
    const bucket = placement.layer === "F.SilkS" || placement.layer === "B.SilkS" ? placement.layer : "Other";
    if (bucket !== side) continue;
    texts.push(bakeTextItem(placement));
  }
  return texts;
}

export interface TextPlacement {
  text: string;
  fontSize: number;
  x: number;
  y: number;
  angleDeg: number;
  flipX: boolean;
  color: number;
  /** Real layer this text renders/gates on (realLayers.ts) -- resolved from
   * item.layer via classifyLayerName, falling back to the footprint's own
   * current flip state ONLY when item.layer doesn't already resolve to a
   * real silk side (Phase A's disclosed simplification: not every corpus
   * item.layer is guaranteed to carry an exact "F.SilkS"/"B.SilkS" string,
   * e.g. a stray board-level text on a non-silk layer). Board-level text
   * (no fp) has no flip state to fall back to, so an unresolved layer there
   * keeps classifyLayerName's raw result, "Other" included -- see
   * realLayers.ts's own module doc comment for what "Other" covers. */
  layer: RealLayerId;
}

/**
 * Pure placement math for one text item -- world position/angle (via
 * transform.ts), the mirror flag, KiCad's real per-side silk color
 * (theme.ts), and the resolved real layer (see TextPlacement.layer) --
 * reference/value text lives on the silk layer in a real KiCad board, so
 * it's colored the same as any other silk line. No PixiJS involved here,
 * so this is directly unit-testable (unlike the Text object itself:
 * constructing one eagerly measures glyph metrics via a real 2D canvas
 * context, which jsdom's test environment doesn't implement -- see
 * bakeTextItem).
 */
export function computeTextPlacement(item: TextItem, fp?: FootprintMeta): TextPlacement {
  const local = { x: item.at[0], y: item.at[1] };
  const pos = fp ? localToWorld(fp, local) : local;
  const angleDeg = item.at[2];
  const classified = classifyLayerName(item.layer);
  const layer: RealLayerId =
    classified === "F.SilkS" || classified === "B.SilkS"
      ? classified
      : fp
        ? fp.flipped
          ? "B.SilkS"
          : "F.SilkS"
        : classified;
  return {
    text: item.text,
    fontSize: Math.max(item.height, 0.1),
    x: pos.x,
    y: pos.y,
    angleDeg,
    flipX: item.mirror,
    color: layer === "B.SilkS" ? KICAD_THEME.silkBack : KICAD_THEME.silkFront,
    layer,
  };
}

/** Thin PixiJS wrapper around a placement: fontSize is set directly in
 * world units (the Text is a child of the same scaled `world` container
 * as everything else, so it needs no separate height-normalizing scale --
 * only the mirror does). */
function bakeTextItem(p: TextPlacement): Text {
  const t = makeCrispText(p.text, p.fontSize, p.color);
  t.scale.x = (p.flipX ? -1 : 1) / TEXT_RASTER_SCALE;
  t.position.set(p.x, p.y);
  // File angles are CCW on screen; Pixi's rotation is clockwise.
  t.rotation = (-p.angleDeg * Math.PI) / 180;
  t.anchor.set(0.5);
  return t;
}
