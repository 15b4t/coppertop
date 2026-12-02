/**
 * Single source of truth for "which real KiCad layer does this object
 * belong to, for visibility/selection purposes" -- shared by bake.ts
 * (which layer group a piece of geometry bakes into) and hittest.ts/
 * engine.ts (which real layer(s) gate a hit-test entry's selectability).
 * Both sides import from here rather than each growing their own copy of
 * this classification, which is exactly how they'd eventually drift apart
 * (a bake bucket rule changing without the matching hit-test rule
 * changing, or vice versa).
 *
 * Real layer scope for this pass (locked decision, see the layer-
 * visibility plan): F.Cu, B.Cu, F.SilkS, B.SilkS, F.CrtYd, B.CrtYd,
 * Edge.Cuts, plus a catch-all "Other" for board-level User/Dwgs/Cmts/Eco
 * *text* only. Explicitly out of scope, disclosed, not an oversight:
 * F.Mask/B.Mask/F.Paste/B.Paste/F.Fab/B.Fab, and User/Dwgs/Cmts/Eco *shape*
 * primitives (gr_line/rect/circle) -- there is no extraction pipeline for
 * either anywhere in this codebase, and this product's own positioning
 * (CLAUDE.md: "KiCad feature parity is explicitly not the goal") doesn't
 * justify building one for an interactive placement/routing canvas when
 * manufacturing-accurate output already exists via real kicad-cli Gerber
 * export (Phase 5). No per-inner-copper-layer split either (OQ-5 stays
 * accepted as one aggregate "either F.Cu or B.Cu" rule, see
 * copperGroupsForMask below) and no real per-board layer-stack read (the
 * UI panel is a fixed row list matching this fixed extraction scope).
 */

export type RealLayerId =
  | "F.Cu"
  | "B.Cu"
  | "F.SilkS"
  | "B.SilkS"
  | "F.CrtYd"
  | "B.CrtYd"
  | "Edge.Cuts"
  | "Other";

/**
 * Maps a pad/segment/via layerMask (1 F.Cu, 2 B.Cu, 4 inner, 8 all-copper/
 * through -- backend/internal/view's padLayerMask/segmentLayerMask/
 * viaLayerMask convention, mirrored in bake.ts's own Segment/Via/Pad doc
 * comments) to which real copper toggle(s) gate it. OQ-5 (the original planning notes
 * phase_01.md, "do inner copper layers need individual visibility") stays
 * resolved as "no dedicated inner toggle" for this pass: an inner or
 * through-hole object is gated by BOTH F.Cu and B.Cu ("either" rule --
 * visible whenever at least one of the two is on, hidden only when both
 * are off), expressed here as membership in both groups rather than a
 * third "inner" toggle nothing in the UI exposes.
 */
export function copperGroupsForMask(mask: number): ("F.Cu" | "B.Cu")[] {
  switch (mask) {
    case 1:
      return ["F.Cu"];
    case 2:
      return ["B.Cu"];
    default:
      // 4 (inner) or 8 (all-copper/through) -- the OQ-5 "either" rule.
      return ["F.Cu", "B.Cu"];
  }
}

/**
 * Which single bake bucket a copper object's layerMask belongs to.
 * Deliberately a single bucket, not the two-element group array
 * copperGroupsForMask returns for hit-testing -- copper geometry can be
 * alpha-dimmed by net highlighting (bake.ts's netAlpha), so an inner/
 * through-hole object (vias are essentially always mask 8 in every real
 * corpus board) must be drawn exactly once, in a bucket whose own
 * visibility is later computed as the OR of the F.Cu/B.Cu toggles
 * (engine.ts's applyRealLayerVisibility) -- drawing it into BOTH a front
 * and a back container instead (the way zones.ts's classifyZoneLayer
 * "both" case duplicates already-triangulated mesh data) would stack two
 * copies of the same dimmed alpha whenever both toggles are on, the
 * default and by far the most common state, visibly darkening every via on
 * every board with net highlighting active. Zone fills have no such
 * problem (never alpha-dimmed), which is why that duplication is fine
 * there but not reused here.
 */
export type CopperBucket = "F.Cu" | "B.Cu" | "both";
export function copperBucketForMask(mask: number): CopperBucket {
  const groups = copperGroupsForMask(mask);
  return groups.length === 2 ? "both" : groups[0];
}

/**
 * Maps a zone's own `layer` field ("F.Cu" | "B.Cu" | "In1.Cu".."In30.Cu")
 * to the same OQ-5 "either" rule copperGroupsForMask expresses for pads/
 * segments/vias -- any inner layer classifies as "both" (gated by F.Cu OR
 * B.Cu, same as an inner-copper pad/via). Unlike copperBucketForMask, zone
 * fills are never alpha-dimmed (zones.ts's buildZoneMesh has no highlight
 * concept at all), so a "both" zone really can be appended into both the
 * front and back triangulated Mesh containers at zero visual cost when
 * both are visible -- see zones.ts's bakeZoneFillsChunked.
 */
export function classifyZoneLayer(layer: string): "F.Cu" | "B.Cu" | "both" {
  if (layer === "F.Cu") return "F.Cu";
  if (layer === "B.Cu") return "B.Cu";
  return "both";
}

/**
 * Exact-match classification of a real KiCad layer name (TextItem.layer,
 * or a footprint/board-level layer string) to this pass's fixed
 * RealLayerId set. Anything not in that set -- F.Mask/F.Paste/F.Fab and
 * friends (explicitly out of scope, see this module's own doc comment),
 * or a genuine User/Dwgs/Cmts/Eco text layer -- falls into "Other", the
 * catch-all bucket for board-level text this pass does still cover.
 */
export function classifyLayerName(layer: string): RealLayerId {
  switch (layer) {
    case "F.Cu":
    case "B.Cu":
    case "F.SilkS":
    case "B.SilkS":
    case "F.CrtYd":
    case "B.CrtYd":
    case "Edge.Cuts":
      return layer;
    default:
      return "Other";
  }
}

/**
 * Maps a silk/courtyard segment's own layer_mask (1 front, 2 back --
 * RoleSilk/RoleCourtyard's shared convention, backend/internal/view/
 * board.go) to the matching RealLayerId for whichever of the two suffixes
 * applies. Both roles only ever emit mask 1 or 2 (layerSideMask on the Go
 * side skips anything else entirely, never appending a record), so this
 * has no "unmatched" branch to report -- 2 is the only value that means
 * back, everything else (in practice just 1) means front.
 */
export function classifySideMask(mask: number, suffix: "SilkS" | "CrtYd"): RealLayerId {
  return (mask === 2 ? `B.${suffix}` : `F.${suffix}`) as RealLayerId;
}

/** Row order/grouping for the sidebar's Layers panel (Phase D) -- grouped
 * Copper / Silkscreen / Courtyard / Board Outline / Other, matching real
 * KiCad's own Layers tab layout (one row per real layer, not a layer×type
 * matrix). Anchor Markers is deliberately NOT here: it's a confirmed
 * engine-only debug aid, not a real KiCad layer, and stays its own
 * always-independent toggle (PCBViewerEngine.setMarkersVisible). */
export const REAL_LAYER_ROWS: { id: RealLayerId; label: string; group: string }[] = [
  { id: "F.Cu", label: "F.Cu", group: "Copper" },
  { id: "B.Cu", label: "B.Cu", group: "Copper" },
  { id: "F.SilkS", label: "F.SilkS", group: "Silkscreen" },
  { id: "B.SilkS", label: "B.SilkS", group: "Silkscreen" },
  { id: "F.CrtYd", label: "F.CrtYd", group: "Courtyard" },
  { id: "B.CrtYd", label: "B.CrtYd", group: "Courtyard" },
  { id: "Edge.Cuts", label: "Board Outline", group: "Board Outline" },
  { id: "Other", label: "Other Text", group: "Other" },
];
