import { Application, Container, FederatedPointerEvent, Graphics, Texture, TilingSprite } from "pixi.js";
import { ProtocolClient, type DecodedBuffer } from "./protocol";
import {
  bakeArcs,
  bakeBoardText,
  bakeFootprintCourtyard,
  bakeFootprintGeometry,
  bakeFootprintMarkers,
  bakeFootprintSilk,
  bakeFootprintText,
  bakeGraphicHighlight,
  bakeGraphics,
  bakeSegmentHighlight,
  bakeSelectionHighlight,
  bakeTextHighlight,
  bakeTraces,
  bakeVias,
  bakeViaHighlight,
  computeFootprintBBox,
  footprintRelevantLayers,
  graphicBBox,
  mirrorFootprintGeometry,
  turnFootprintTo,
  parseArcs,
  parseCourtyard,
  parseGraphics,
  parsePads,
  parseSilk,
  parseTraces,
  parseVias,
  segmentBBox,
  textBBox,
  viaBBox,
  type CopperArc,
  type CourtyardSegment,
  type GraphicsSegment,
  type Segment,
  type Via,
  type Pad,
  type SilkSegment,
} from "./bake";
import { pickGridSpacingMm, positiveMod } from "./grid";
import { bakeRatsnest, computeRatsnest, type RatsnestMode } from "./ratsnest";
import { bakeZoneFillsChunked } from "./zones";
import { filterVisibleEntries, SpatialGrid, intersects, type BBox, type HitTestEntry } from "./hittest";
import { classifyLayerName, copperBucketForMask, copperGroupsForMask, REAL_LAYER_ROWS, type RealLayerId } from "./realLayers";
import { DragSession, snap, type Point } from "./lift";
import { findSnapCandidate } from "./routingSnap";
import { findClearanceViolations, ClearanceIndex, type ClearanceHit } from "./clearanceCheck";
import { computeAlignedPositions, type AlignItem, type AlignMode } from "./align";
import { KICAD_THEME } from "./theme";
import { runPcbLiveChecks } from "./pcbLiveChecks";
import { contentBounds } from "./contentBounds";
import type { Violation } from "../shared/violations";
import type {
  Action,
  BoardLoadMeta,
  ControlFrame,
  CreateGraphicParams,
  CreateTextParams,
  CreateTraceParams,
  CreateViaParams,
  DuplicateObjectParams,
  EditObjectParams,
  FootprintMeta,
  NackReason,
  SetLockedParams,
  TextItem,
  Zone,
} from "../shared/protocol";

/** Which pointer gesture the canvas is currently interpreting (the object
 * lifecycle protocol on top of Phase 1's footprint-only select/drag). Tool
 * state lives in the engine, not React, per the engine/UI split -- Toolbar/RoutingPanel
 * only ever call setToolMode and read it back via toolModeChanged.
 * "zone"/"footprint"/"graphic"/"text" are this session's addition (the object lifecycle protocol's
 * remaining CREATE_* types) -- see ZonePanel/FootprintPanel/
 * GraphicTextPanel. */
export type ToolMode = "select" | "trace" | "via" | "zone" | "footprint" | "graphic" | "text";

/** What kind of object is currently selected -- disambiguates a footprint
 * (draggable, has MOVE/ROTATE/FLIP) from a segment/via/graphic/text (no
 * move mutation exists for any of them; only EDIT_OBJECT/DELETE_OBJECT
 * apply). A zone is deliberately NOT one of these: this first cut has no
 * canvas hit-test for a filled polygon, so an existing zone can be created
 * but not yet selected/edited/deleted from the canvas (disclosed gap, see
 * ZonePanel's own doc comment). */
export type SelectedKind = "footprint" | "segment" | "via" | "graphic" | "text";

/** A trace segment created (or restored by undo/redo) THIS session, keyed
 * by its server-assigned UUID. A pre-existing segment (already in the
 * uploaded file) now also carries a real identity and layer
 * (BoardLoadMeta.trace_uuids, Segment.layerMask -- backend/internal/view's
 * Traces/segmentLayerMask, 2026-09-16) and the backend already supports
 * EDIT_OBJECT/DELETE_OBJECT against it (kicad.fullyIndexedTopLevelKinds
 * already lists "segment"/"via") -- but this client doesn't yet wire
 * click-to-select/move/delete for one, only session-created ones (that's
 * separate, not-yet-scoped follow-up work; pre-existing segments/vias are
 * currently only consulted read-only, by the routing tools' snap lookup,
 * findSnapCandidate). `layer` is kept for the inspector display only. */
interface SessionSegment extends Segment {
  layer: string;
}

/** Via counterpart to SessionSegment -- same note applies. */
interface SessionVia extends Via {
  layer1: string;
  layer2: string;
}

/** Client-side defaults for CREATE_TRACE/CREATE_VIA parameters, used as a
 * fallback: `net` is sent as 0 (unconnected) only when resolveSnap doesn't
 * land the placement point on an existing pad/track/via (see
 * resolveSnap/findSnapCandidate) -- otherwise the new object inherits
 * whatever net it snapped onto, and width/viaSize come from
 * defaultNetClass instead of these fields when a net was actually
 * resolved (see defaultNetClass's own doc comment for why only the
 * Default net class, not a fully general one). */
interface RoutingSettings {
  width: number;
  layer: "F.Cu" | "B.Cu";
  viaSize: number;
  viaDrill: number;
}

const DEFAULT_ROUTING_SETTINGS: RoutingSettings = { width: 0.25, layer: "F.Cu", viaSize: 0.6, viaDrill: 0.3 };

/** The routing-relevant subset of a real net class's fields
 * (backend/internal/kicadpro's net-class model; frontend/src/ui/api.ts's
 * NetClass has the full set already exposed via getNetClasses). Kept as
 * its own small local shape (not an import of ui/api.ts's NetClass) so
 * src/engine/ stays decoupled from src/ui/'s REST types -- RoutingPanel
 * maps the fetched NetClass onto this before calling setDefaultNetClass,
 * the same "UI fetches, engine just holds the resolved value" split
 * RoutingSettings itself already uses.
 *
 * `clearance` is the one real (never fabricated) value the live-clearance
 * check (clearanceCheck.ts, R-PCB-10/R-PCB-11) is allowed to use -- same
 * "Default class only, not full per-net-class resolution" simplification
 * as trackWidth/viaDiameter/viaDrill (OQ-6, docs/history/plan/phase_07.md, is still
 * open beyond that). The check simply doesn't run at all while this is
 * null, rather than falling back to any hardcoded number. */
interface DefaultNetClassValues {
  trackWidth: number;
  viaDiameter: number;
  viaDrill: number;
  clearance: number;
}

/** Client-side defaults for CREATE_ZONE's parameters (ZonePanel). Net/
 * net_name default to unconnected (0/""), matching RoutingSettings' own
 * "hand-drawn objects are unconnected" convention -- there is still no
 * net-class model driving these (same RoutingSettings note above). */
interface ZoneDrawSettings {
  layer: "F.Cu" | "B.Cu";
  net: number;
  netName: string;
  clearance: number;
  minThickness: number;
  thermalGap: number;
  thermalBridgeWidth: number;
  connectPadsSolid: boolean;
}

const DEFAULT_ZONE_SETTINGS: ZoneDrawSettings = {
  layer: "F.Cu",
  net: 0,
  netName: "",
  clearance: 0.2,
  minThickness: 0.15,
  thermalGap: 0.2,
  thermalBridgeWidth: 0.4,
  connectPadsSolid: false,
};

/** Client-side defaults for CREATE_GRAPHIC (GraphicTextPanel's outline
 * tool). Scoped to Edge.Cuts only -- see beginGraphicDraw's doc comment for
 * why the layer itself isn't a user-facing setting here. */
interface GraphicDrawSettings {
  width: number;
}

const DEFAULT_GRAPHIC_SETTINGS: GraphicDrawSettings = { width: 0.15 };

/** Client-side defaults for CREATE_TEXT (GraphicTextPanel's text tool). */
interface TextPlaceSettings {
  text: string;
  layer: "F.SilkS" | "B.SilkS";
  height: number;
  thickness: number;
}

const DEFAULT_TEXT_SETTINGS: TextPlaceSettings = { text: "TEXT", layer: "F.SilkS", height: 1, thickness: 0.15 };

/** Maps a via's two copper layers to the layer_mask enum (0=F.Cu,
 * 1=B.Cu, 2=inner, 3=all copper/through-hole). Every via this client can
 * create is F.Cu<->B.Cu (no blind/buried via UI exists), so this always
 * resolves to 3; kept as a real function rather than a hardcoded constant
 * so it stays correct if that ever changes. */
/** layerMask uses the same bit convention the backend now computes
 * (view.viaLayerMask/segmentLayerMask/padLayerMask, backend/internal/view):
 * F.Cu=1, B.Cu=2, inner=4, all-copper/through=8. A hand-drawn via is
 * always F.Cu/B.Cu today (CREATE_VIA's own layer1/layer2 params --
 * RoutingPanel's tool has no inner-layer option), so this always resolves
 * to 8 in practice; written to match the general rule anyway so it stays
 * correct if that ever changes. */
function viaLayerMaskFor(layer1: string, layer2: string): number {
  const layers = new Set([layer1, layer2]);
  const hasF = layers.has("F.Cu");
  const hasB = layers.has("B.Cu");
  if (hasF && hasB) return 8;
  if (hasF) return 1;
  if (hasB) return 2;
  return 4;
}

/** Single-layer counterpart to viaLayerMaskFor, same convention, for a
 * hand-drawn trace's own single (layer ...) value (RoutingSettings.layer,
 * "F.Cu" | "B.Cu" only -- the trace tool has no inner-layer option). */
function segmentLayerMaskFor(layer: string): number {
  if (layer === "F.Cu") return 1;
  if (layer === "B.Cu") return 2;
  return 4;
}

/** Splits a list of already-baked copper objects (traces/vias -- anything
 * with its own layerMask) into real-layer visibility's three buckets
 * (realLayers.ts's copperBucketForMask), so rebake() can call bakeTraces/
 * bakeVias once per bucket with those functions themselves left unchanged
 * -- pads can't use this (see rebakeGeometry's own doc comment), but traces
 * and vias aren't addressed by a range into a shared array the way pads
 * are, so partitioning the input array upstream is the simpler option for
 * them. */
function partitionByCopperBucket<T extends { layerMask: number }>(
  items: T[],
): { front: T[]; back: T[]; both: T[] } {
  const front: T[] = [];
  const back: T[] = [];
  const both: T[] = [];
  for (const item of items) {
    const bucket = copperBucketForMask(item.layerMask);
    if (bucket === "F.Cu") front.push(item);
    else if (bucket === "B.Cu") back.push(item);
    else both.push(item);
  }
  return { front, back, both };
}

export type ConnectionState = "disconnected" | "connecting" | "connected";

export interface EngineEvents {
  selectionChanged: string[];
  docVersionChanged: number;
  connectionStateChanged: ConnectionState;
  leaseChanged: boolean;
  /** Fired whenever a mutation never made it to the server (locked, caught
   * client-side before sending) or was NACK'd (every other reason). The UI
   * has no other visibility into this today -- the NACK itself was only
   * ever console.warn'd. */
  mutationRejected: { reason: NackReason; detail?: string };
  /** Fired by setToolMode -- RoutingPanel reflects the active tool without
   * owning the state itself (the engine owns tool state, React only
   * calls imperative methods and listens). */
  toolModeChanged: ToolMode;
  /** Fired at the end of every rebake() with the fresh incomplete-net
   * count (LayersPanel's Ratsnest section). Deliberately separate from
   * docVersionChanged: setRatsnestMode/setHighlightedNet trigger a rebake
   * (and so a ratsnest recompute) without any real doc_version change --
   * docVersionChanged alone would leave the panel showing a stale count
   * right after switching modes or nets. */
  ratsnestChanged: number;
  /** Fired at the end of every rebake() with the current live (client-side)
   * DRC findings (pcbLiveChecks.ts) -- advisory only, never gates anything;
   * the real kicad-cli-backed DRC panel stays authoritative. */
  liveViolationsChanged: Violation[];
  /** Cursor world position in mm, throttled to <=10Hz like every other
   * event here -- per-frame position never crosses this boundary, only a
   * coarse "where roughly is the cursor now" sample for a status-bar
   * readout. `null` when the pointer leaves the canvas. */
  cursorMoved: { xMm: number; yMm: number } | null;
}

type Listener<T> = (payload: T) => void;

// EngineEventBus is the only channel between the engine and the React shell
// Events are coarse and throttled to <=10Hz; per-frame values
// (cursor position, drag delta) never cross this boundary.
class EngineEventBus {
  private listeners = new Map<keyof EngineEvents, Set<Listener<unknown>>>();

  on<K extends keyof EngineEvents>(
    event: K,
    listener: Listener<EngineEvents[K]>,
  ): () => void {
    const set = this.listeners.get(event) ?? new Set<Listener<unknown>>();
    this.listeners.set(event, set);
    set.add(listener as Listener<unknown>);
    return () => set.delete(listener as Listener<unknown>);
  }

  emit<K extends keyof EngineEvents>(event: K, payload: EngineEvents[K]): void {
    this.listeners.get(event)?.forEach((listener) => listener(payload));
  }
}

/**
 * PCBViewerEngine owns the canvas, the PixiJS render loop, and the WS
 * protocol connection. It is PURE TypeScript: no React import, ever.
 * React may call its imperative methods but must never re-render as a
 * consequence of a frame tick.
 *
 * Known simplifications versus the full spec (tracked, not hidden):
 * - The drag lift only excludes the dragged footprint's real pad/silk
 *   geometry and its origin marker from the baked layers (rebakeGeometry/
 *   rebakeMarkers) and shows a plain marker dot moving in their place --
 *   it does not re-emit the footprint's real pad/silk shapes into a
 *   HotContainer that moves with the cursor. The moved geometry only
 *   reappears, in its new position, once the gesture ends and a full
 *   rebake() runs.
 * - Text is a cached PixiJS Text (bitmap-rendered), not KiCad's stroke
 *   font (OQ-3) -- glyph shapes won't match KiCad exactly.
 * - Copper trace arcs (bakeArcs) render as a straight start-end chord, not
 *   their true curve -- see bakeArcs's own doc comment for why (no real
 *   corpus board has one to verify a flattening implementation against).
 * - A PATCH triggers a full re-bake (draws every footprint fresh, not just
 *   the moved one); ACK does not re-bake the whole board -- it applies the
 *   already-known-correct optimistic value locally instead (see
 *   moveSelected's doc comment), which is cheaper and is what NACK rolls
 *   back from.
 */

/**
 * Serializes PixiViewerEngine construction/teardown per canvas element.
 *
 * React 18 StrictMode's dev-mode mount -> unmount -> mount cycle
 * constructs a *second* engine against the very same canvas synchronously,
 * before the first engine's own app.init()/app.destroy() have settled --
 * two independent PixiJS Applications each calling canvas.getContext(...)
 * on the SAME canvas element races real WebGL context creation and (later)
 * forced context loss against each other. Which one "wins" is
 * scheduler-dependent: sometimes the survivor
 * gets a working context and renders fine, sometimes its context gets
 * stomped by the other Application's init or destroy landing at the wrong
 * moment -- producing exactly the unpredictable "blank canvas, no errors"
 * (or, before destroy()'s own removeView fix, a shader-error storm)
 * reports this was chased down from. Making every new engine's app.init()
 * wait for the *previous* engine's app.destroy() to fully complete on that
 * same canvas removes the race at its source instead of patching whichever
 * downstream symptom happened to be reproducible.
 */
const canvasLifecycle = new WeakMap<HTMLCanvasElement, Promise<void>>();
export class PCBViewerEngine {
  readonly events = new EngineEventBus();
  private readonly app: Application;
  private readonly world: Container;
  private destroyed = false;

  private protocol: ProtocolClient | null = null;
  private meta: BoardLoadMeta | null = null;
  private pendingBuffers = new Map<number, DecodedBuffer>();
  private hitGrid: SpatialGrid | null = null;
  /** Every entry buildHitGrid fed into this.hitGrid, kept alongside it
   * (SpatialGrid itself only exposes point hitTest) so a marquee-select
   * drag can test every candidate's bbox against the drag rectangle --
   * see resolveMarquee. */
  private hitGridEntries: HitTestEntry[] = [];
  private readonly dragSession = new DragSession();
  private markersLayer: Graphics | null = null;
  /** Anchor Markers' own always-independent toggle (locked decision, see
   * realLayers.ts's module doc comment) -- deliberately NOT part of
   * realLayerVisibility below, since it isn't a real KiCad layer. */
  private markersVisible = true;
  /** Real per-side copper geometry (real-layer visibility's F.Cu/B.Cu
   * split, replacing the old combined tracesLayer/viasLayer/arcsLayer/
   * geometryLayer(pads)). "Both" holds inner-copper/through-hole objects
   * (layerMask 4/8) under OQ-5's "either F.Cu or B.Cu" rule -- see
   * realLayers.ts's copperBucketForMask doc comment for why this is a
   * dedicated bucket rather than duplicating the same object into both the
   * front and back Graphics (net-highlight alpha-dimming would otherwise
   * stack on every via, which is essentially always layerMask 8 in every
   * real corpus board). arcsBothLayer doesn't exist -- bakeArcs has no
   * per-segment layer data at all (its own doc comment), so every arc
   * always lands in arcsFrontLayer unconditionally. */
  private tracesFrontLayer: Graphics | null = null;
  private tracesBackLayer: Graphics | null = null;
  private tracesBothLayer: Graphics | null = null;
  private viasFrontLayer: Graphics | null = null;
  private viasBackLayer: Graphics | null = null;
  private viasBothLayer: Graphics | null = null;
  private arcsFrontLayer: Graphics | null = null;
  /** Pad geometry, same per-bucket split as traces/vias -- kept as its own
   * set of fields (not merged into one "copper" Graphics) specifically
   * because rebakeGeometry (the drag-lift's partial re-bake) must be able
   * to replace just these three without touching the traces/vias/arcs
   * Graphics already baked earlier in the same rebake() -- a footprint drag
   * never moves traces/vias/arcs, only the dragged footprint's own pads/
   * silk/courtyard. */
  private padsFrontLayer: Graphics | null = null;
  private padsBackLayer: Graphics | null = null;
  private padsBothLayer: Graphics | null = null;
  /** Silk lines, same per-side split, same drag-lift-partial-rebake reason
   * as pads (rebakeSilk). Silk has no "both" bucket -- KiCad has no inner-
   * layer silk, so every segment is real per-segment layerMask 1 or 2
   * (Phase A's extractLayeredSegments never emits anything else). */
  private silkFrontLayer: Graphics | null = null;
  private silkBackLayer: Graphics | null = null;
  /** Footprint reference text and board-level gr_text classified to this
   * silk side (realLayers.ts's classifyLayerName via computeTextPlacement's
   * own resolved `layer`) -- share silkFrontLayer/silkBackLayer's own
   * F.SilkS/B.SilkS visibility toggle (applyRealLayerVisibility) without
   * being literal children of those Graphics (a Graphics can't parent a
   * Text). Rebuilt only by a full rebake(), never by rebakeSilk's drag-lift
   * partial update -- matching this engine's pre-existing behavior of a
   * footprint's reference text staying in place during its own drag (it
   * was never part of the lift-exclusion mechanism to begin with). */
  private silkFrontTextLayer: Container | null = null;
  private silkBackTextLayer: Container | null = null;
  /** Real courtyard polygon segments (Phase A), same per-side split as
   * silk -- replaces the old single courtyardLayer bbox-outline Graphics. */
  private courtyardFrontLayer: Graphics | null = null;
  private courtyardBackLayer: Graphics | null = null;
  /** Board-level text that doesn't classify to a real silk side (User/
   * Dwgs/Cmts/Eco text, realLayers.ts's "Other" catch-all -- see
   * bakeBoardText's own doc comment for why this is also a safety net
   * against silently dropping a stray non-silk text item). */
  private otherTextLayer: Container | null = null;
  private selectionLayer: Container | null = null;
  /** Board outline (Edge.Cuts) -- renamed from outlineLayer now that it has
   * a real-layer visibility toggle of its own rather than an engine-only
   * render-group name. */
  private edgeCutsLayer: Graphics | null = null;
  private zoneLayer: Container | null = null;
  /** zoneLayer's two independently-toggled children (real-layer
   * visibility's F.Cu/B.Cu split for zone fills, routed by
   * zones.ts's classifyZoneLayer) -- see addOrRebuildZoneLayer. */
  private zoneFrontGroup: Container | null = null;
  private zoneBackGroup: Container | null = null;
  /** The meta.zones array this.zoneLayer was built from (identity, not
   * value, comparison -- see addOrRebuildZoneLayer). */
  private zoneBakeSource: Zone[] | null = null;
  /** Bumped every time addOrRebuildZoneLayer starts a fresh zone bake;
   * lets a superseded in-flight bake notice it's stale (see zones.ts's
   * BakeZoneFillsOptions.shouldContinue doc comment). */
  private zoneBakeGeneration = 0;
  /** Real per-KiCad-layer visibility for the sidebar's Layers panel
   * (realLayers.ts's RealLayerId/REAL_LAYER_ROWS) -- replaces the old
   * engine-render-group-only layerVisibility/RenderLayerName. Unlike that
   * predecessor, these really do correspond 1:1 with F.Cu/B.Cu/F.SilkS/
   * B.SilkS/F.CrtYd/B.CrtYd/Edge.Cuts, plus an "Other" catch-all for
   * non-silk board text -- see realLayers.ts's own module doc comment for
   * this pass's exact scope and disclosed exclusions. Hiding a layer also
   * makes its objects unselectable (hittest.ts's real-layer gating) --
   * visibility gates selection, a locked product decision, not a future
   * "active layer" concept. */
  private realLayerVisibility: Record<RealLayerId, boolean> = Object.fromEntries(
    REAL_LAYER_ROWS.map((row) => [row.id, true]),
  ) as Record<RealLayerId, boolean>;
  /** Non-null while a net is highlighted from the sidebar's nets panel:
   * bakeTraces/bakeVias/bakeFootprintGeometry dim everything else instead
   * of just this one net, the same "brighten what matches, dim the rest"
   * idea KiCad's own net highlight uses (LAYER_RATSNEST aside, real KiCad
   * dims non-highlighted copper rather than hiding it outright). */
  private highlightedNetId: number | null = null;
  /** Sidebar layers-panel entry point (Ratsnest section): "all" nets,
   * only the currently highlightedNetId ("selected"), or "off" -- a
   * 3-state control, so it lives outside realLayerVisibility (that's plain
   * on/off). Recomputed on every rebake(), the same cadence traces/vias/
   * pads already recompute at (architecture/docs/architecture/frontend-
   * rendering-and-ui.md's "The coppertop redesign": "recomputed on every
   * footprint move"). */
  private ratsnestMode: RatsnestMode = "all";
  private ratsnestLayer: Graphics | null = null;
  /** Backs the sidebar's "Incomplete nets" count (mirrors NetsPanel's own
   * boardMeta-getter pattern -- a plain read, refreshed on
   * docVersionChanged, not a per-frame value). */
  private incompleteRatsnestNetCount = 0;
  /** The visible alignment grid (a screen-space TilingSprite, not a child
   * of `this.world` -- see grid.ts's own doc comment for why: rebake()'s
   * world.removeChildren() must never touch it). null until the first
   * updateGrid() call, which only happens once `this.app` is ready. */
  private gridSprite: TilingSprite | null = null;
  private gridTexture: Texture | null = null;
  private gridVisible = true;
  /** Last time cursorMoved was emitted (performance.now(), ms) -- caps the
   * event to <=10Hz per the event-bus contract above; pointermove fires far
   * faster than that. */
  private lastCursorEmit = 0;
  private decodedPads: Pad[] = [];
  private decodedSilk: SilkSegment[] = [];
  private decodedCourtyard: CourtyardSegment[] = [];
  /** Every currently-lifted footprint's real pad/silk geometry, re-baked
   * once each at local-origin (its own pos zeroed out, angle/flip
   * preserved) so each is already correctly rotated/mirrored, then placed
   * as a child of this shared Container at its own absolute start
   * position. pointermove then only ever sets the CONTAINER's own
   * position to the pointer's raw (dx, dy) since drag start -- PixiJS
   * composes that with each child's own position automatically, so a
   * multi-footprint drag needs exactly one shared delta, not N independent
   * ones (see DragState's own doc comment). Never rebuilds geometry
   * mid-drag (transform only). */
  private hotGeometry: Container | null = null;

  /** Non-null while one or more footprints are being dragged together.
   * uuids is every LIFTED footprint (the unlocked subset of whatever was
   * selected when the drag began -- a locked member of the selection is
   * excluded from the lift entirely, same rule as a lone locked
   * footprint's today). startPositions is each one's own authoritative
   * (x, y) at drag start, keyed by uuid -- pointerup computes each one's
   * own final position as startPositions.get(uuid) + the one shared
   * (dx, dy), then sends one MOVE_COMPONENT per uuid. */
  private drag: {
    uuids: string[];
    startWorld: { x: number; y: number };
    startPositions: Map<string, { x: number; y: number }>;
  } | null = null;

  /** An empty-space pointerdown pans the camera instead of lifting a
   * footprint. Screen-space (not world-space) deltas, since world.position
   * lives in the (unscaled) stage's coordinate space. */
  private pan: { startScreen: { x: number; y: number }; startPos: { x: number; y: number } } | null =
    null;
  /** Non-null while a Shift+drag from empty canvas is building a marquee
   * (box) selection -- see onPointerDown's own comment for why this is
   * shift-gated rather than replacing plain-drag's existing pan gesture. */
  private marqueeStart: { x: number; y: number } | null = null;
  private marqueeLayer: Graphics | null = null;
  private cameraInitialized = false;
  /** Bounds fitToView()'s zero-screen retry (see its own doc comment) so a
   * canvas that never gets a real size (e.g. a detached/hidden tab) can't
   * schedule requestAnimationFrame callbacks forever. */
  private fitToViewRetries = 0;

  /** Every in-flight mutation whose optimistic local apply a NACK would
   * need to roll back ("NACK ... client rolls back to pre-drag
   * transform"), keyed by the protocol seq ACK/NACK answers. A
   * multi-footprint move sends one MOVE_COMPONENT per footprint, so N of
   * these can legitimately be pending at once; moveSelectedMany/
   * rotateSelected/flipSelected each refuse to start a new gesture against
   * a uuid that already has one pending (isPendingFor), which is what
   * actually keeps a single uuid's rollback data from being silently
   * overwritten by a second gesture on the SAME object before the first's
   * ACK/NACK returns -- a pending move on a DIFFERENT uuid no longer blocks
   * this one, unlike the single-slot version this replaces. */
  private pendingRollbacks = new Map<
    number,
    { uuid: string; pos: [number, number, number]; layer: string; flipped: boolean }
  >();

  /** Every seq a duplicateUuids (Ctrl+C/V/D) send is still waiting on --
   * checked in handleControlFrame's ACK case so the resulting new object
   * gets selected as its ACK arrives (see that case's own comment). */
  private pendingDuplicateSeqs = new Set<number>();
  /** uuids to duplicate on the next pasteClipboard() -- populated by
   * copySelection. Holds uuids only, not a geometry snapshot: paste
   * re-reads each one's live state via DUPLICATE_OBJECT's source_uuid at
   * send time, so if a copied object was deleted since, the server just
   * NACKs unknown_target for that one entry and paste silently skips it --
   * a disclosed, acceptable limitation rather than a snapshot-based
   * clipboard needing its own separate geometry-tracking machinery. */
  private clipboard = new Set<string>();

  /** Every currently multi-selected footprint (uuid -> "footprint";
   * multi-select is deliberately footprint-only -- segments/vias/graphics/
   * text have no MOVE mutation to drag with and no meaningful multi-object
   * batch operation here, so a click on one of them always falls back to
   * the single-object selectedUuid/selectedKind path below, clearing this
   * map). Insertion-ordered: selectedUuid/selectedKind always mirror
   * whichever entry was most recently added (or the sole remaining one
   * after a toggle-off), so rotate/flip/inspector single-object editing --
   * which have no multi-object form -- still have one well-defined target
   * even when several footprints are selected. */
  private selectedUuids = new Map<string, SelectedKind>();
  private selectedUuid: string | null = null;
  private selectedKind: SelectedKind | null = null;
  private writeAccess = false;
  private docVersion = 0;

  // --- Object lifecycle protocol: routing tools -----------------------

  private toolMode: ToolMode = "select";
  private routingSettings: RoutingSettings = { ...DEFAULT_ROUTING_SETTINGS };
  /** Every segment/via CREATE_TRACE/CREATE_VIA has produced (or undo/redo
   * has restored) this session, keyed by server-assigned UUID -- see
   * SessionSegment's doc comment for why this can't cover pre-existing
   * objects from the uploaded file. Cleared on a fresh BOARD_LOAD_META
   * (handleBoardLoadMeta): a RESYNC's follow-up BOARD_LOAD re-serializes
   * the whole board from the server's AST, which by then already includes
   * anything created earlier in the session, so these would otherwise be
   * double-baked. */
  private sessionSegments = new Map<string, SessionSegment>();
  private sessionVias = new Map<string, SessionVia>();
  /** Non-null while the trace tool has a start point placed and is
   * tracking the pointer toward an end point (pointerdown -> pointerup is
   * one CREATE_TRACE gesture, matching "one mutation per gesture"). netId
   * is whatever resolveSnap resolved the start point to (0 if it didn't
   * land on an existing pad/track/via). */
  private traceDraw: { start: Point; netId: number } | null = null;
  /** The rubber-band preview line shown while traceDraw is active. Never
   * baked/sent as a mutation -- purely a visual aid, redrawn on
   * pointermove, the creation-tool equivalent of lift.ts's HotContainer. */
  private tracePreviewLayer: Graphics | null = null;
  /** Redrawn alongside tracePreviewLayer while traceDraw is active: one
   * ring per current findClearanceViolations hit, R-PCB-14's "highlight
   * keep-out regions around the trace head as it moves" -- purely visual,
   * same never-baked/never-sent role as tracePreviewLayer itself. Empty
   * (cleared, not destroyed) when there are no hits, so it doesn't need
   * recreating every frame the way tracePreviewLayer's own clear()+redraw
   * pattern already doesn't. */
  private clearanceHighlightLayer: Graphics | null = null;
  /** Built once in beginTraceDraw (not per pointermove -- see
   * ClearanceIndex's own doc comment for the real, measured cost that
   * makes this matter) over this bake's decoded board state, then reused
   * by every pointermove of that same gesture. null whenever traceDraw
   * itself is null, or if there's no real clearance value to check
   * against yet -- see findLiveClearanceHits. */
  private clearanceIndex: ClearanceIndex | null = null;
  /** Non-null between pointerdown and pointerup while the via tool is
   * active -- a via has no meaningful "drag", so this just carries the
   * already-snapped placement point (and its resolved net, same rule as
   * traceDraw.netId) through to pointerup, which is where CLAUDE.md's
   * frontend conventions say the mutation must be sent from. */
  private viaPlacementPoint: { x: number; y: number; netId: number } | null = null;
  /** Client-side grid snap for routing tools, matching DragSession's own
   * default (grid snap) -- applied before every CREATE_TRACE/CREATE_VIA is
   * sent, never after. */
  private readonly routingGridMm = 0.1;
  /** Every decoded trace/via this bake, buffer-decoded + session-created
   * merged exactly like rebake()'s own local `traces`/`vias` -- stored so
   * resolveSnap and findLiveClearanceHits (R-PCB-11's obstacle query) can
   * consult live board geometry outside of rebake() itself. */
  private decodedTraces: Segment[] = [];
  private decodedVias: Via[] = [];
  /** How close (in board mm) a trace/via placement point must land to an
   * existing pad/track-endpoint/via for resolveSnap to snap onto it and
   * inherit its net, instead of falling back to plain grid-snap at net 0.
   * Deliberately smaller than routingGridMm's 0.1mm-grid unit multiples a
   * typical footprint uses (0.5mm/0.65mm/1.27mm pin pitch, per the real
   * corpus boards this project already cites elsewhere) so two adjacent
   * pads never both fall within radius of the same click. */
  private readonly snapRadiusMm = 0.3;
  /** The project's "Default" net class's track-width/via-size values
   * (pushed in from RoutingPanel via setDefaultNetClass -- see that
   * method's own doc comment for why only the Default class, not full
   * pattern-based per-net-class resolution). null until RoutingPanel's
   * fetch resolves, or if the project has no .kicad_pro net-class data at
   * all -- either way, every new trace/via just falls back to
   * routingSettings' hardcoded defaults, exactly like before this existed. */
  private defaultNetClass: DefaultNetClassValues | null = null;

  // --- Object lifecycle protocol: zone/footprint/graphic/text tools ---

  /** Every CREATE_GRAPHIC this session has produced (or undo/redo has
   * restored), keyed by server-assigned UUID -- same "no UUID exists in
   * the uploaded file's buffer" limitation as SessionSegment, applied to
   * board-outline graphics. */
  private sessionGraphics = new Map<string, GraphicsSegment>();
  /** Every CREATE_TEXT this session has produced (or undo/redo has
   * restored), keyed by server-assigned UUID -- same limitation, applied
   * to board-level text. Unlike segments/vias/graphics, board_texts on
   * BoardLoadMeta is already a plain array (not a binary buffer), but a
   * session-created one still needs its own UUID-keyed tracking so it can
   * be selected/edited/deleted the same way. */
  private sessionTexts = new Map<string, TextItem>();
  private zoneDrawSettings: ZoneDrawSettings = { ...DEFAULT_ZONE_SETTINGS };
  private graphicDrawSettings: GraphicDrawSettings = { ...DEFAULT_GRAPHIC_SETTINGS };
  private textPlaceSettings: TextPlaceSettings = { ...DEFAULT_TEXT_SETTINGS };
  /** The footprint library ID (footprintlib's "Library:Name") armed for
   * the next canvas click while toolMode is "footprint" -- null means the
   * tool is active but nothing has been picked from FootprintPanel's
   * search results yet, so a click does nothing. */
  private footprintToPlace: string | null = null;
  /** Non-null between pointerdown and pointerup while the footprint tool
   * is active and armed -- same "no drag, just a snapped placement point"
   * role as viaPlacementPoint. */
  private footprintPlacementPoint: Point | null = null;
  /** Non-null while the zone tool has at least one vertex placed --
   * click adds a vertex; clicking near the first vertex again (or Enter)
   * closes the polygon and sends CREATE_ZONE (matching "one mutation per
   * gesture", extended here to "one mutation per polygon" since a zone
   * outline is inherently multi-point, unlike a trace's single segment). */
  private zoneDraw: { points: Point[] } | null = null;
  /** The in-progress polygon + closing rubber-band line shown while
   * zoneDraw is active -- same non-baked, redrawn-on-pointermove role as
   * tracePreviewLayer. */
  private zonePreviewLayer: Graphics | null = null;
  /** Non-null while the outline (CREATE_GRAPHIC) tool has a start point
   * placed -- same shape/role as traceDraw, scoped to Edge.Cuts. */
  private graphicDraw: { start: Point } | null = null;
  private graphicPreviewLayer: Graphics | null = null;
  /** Non-null between pointerdown and pointerup while the text tool is
   * active -- same "no drag, just a snapped placement point" role as
   * viaPlacementPoint. */
  private textPlacementPoint: Point | null = null;

  private readonly wheelHandler = (ev: WheelEvent) => this.onWheel(ev);
  private readonly keydownHandler = (ev: KeyboardEvent) => this.onKeyDown(ev);
  // PixiJS's own ContextSystem already listens for these and does
  // event.preventDefault() (required for the browser to ever restore the
  // context) plus a contextChange runner that re-uploads GPU resources on
  // restore. What it does NOT do is stop the render loop in between --
  // without this, the ticker keeps calling gl draw calls against a lost
  // context every single frame, each one failing shader compilation and
  // logging (PixiJS Error: Could not retrieve shader source / Could not
  // initialize shader / gl.getProgramInfoLog() null / Attribute ... not
  // present), forever, while the canvas just stays blank. Real context loss
  // happens for reasons outside this app's control -- GPU driver reset,
  // the browser's per-tab/per-process WebGL context budget being exceeded
  // by other tabs -- so this isn't hypothetical hardening.
  private readonly contextLostHandler = (ev: Event) => this.onContextLost(ev);
  private readonly contextRestoredHandler = () => this.onContextRestored();
  private readonly canvas: HTMLCanvasElement;
  /** Resolves once PixiJS's async init has finished (app.stage/app.screen
   * exist), or false if init failed. connect() waits on this before opening
   * the socket -- app.init() is async but BOARD_LOAD can round-trip over a
   * local WS faster than it resolves, and handleBoardLoadEnd's rebake()
   * calls fitToView(), which reads this.app.screen. Without this gate that
   * races and throws "Cannot read properties of undefined (reading
   * 'screen')" on a fast enough connection, aborting the first rebake
   * before layer visibility/camera fit run. */
  private readonly ready: Promise<boolean>;

  constructor(canvas: HTMLCanvasElement) {
    this.canvas = canvas;
    this.app = new Application();
    this.world = new Container();
    // See canvasLifecycle's own doc comment: waiting for any prior
    // engine's teardown on this exact canvas before calling app.init()
    // is what actually prevents two Applications from racing over the
    // same canvas's WebGL context. Resolves immediately (Promise.resolve())
    // when nothing was ever torn down on this canvas before -- the normal,
    // non-StrictMode case.
    const priorTeardown = canvasLifecycle.get(canvas) ?? Promise.resolve();
    this.ready = priorTeardown
      .then(() =>
        this.app.init({
          canvas,
          resizeTo: canvas.parentElement ?? window,
          antialias: true,
          // Real KiCad PCB editor background (LAYER_PCB_BACKGROUND,
          // theme.ts) -- not plain black.
          backgroundColor: KICAD_THEME.background,
        }),
      )
      .then(() => {
        // Under React 18 StrictMode's dev-mode mount -> unmount -> mount
        // cycle, destroy() can run (synchronously, right after
        // construction) *before* this callback -- app.init() is still
        // pending at that point. Without this guard, this callback still
        // fires afterward (a promise chain doesn't care that destroy() was
        // called) and attaches wheel/keydown/contextlost/contextrestored
        // listeners onto a canvas for an instance that's already torn
        // down -- permanently, since destroy() only removes listeners it
        // believes it already added. The contextlost one is the one that
        // actually bites: it later fires `this.app.ticker.stop()` against
        // an Application whose own (correctly deferred) `app.destroy()`
        // call already ran, throwing "Cannot read properties of null
        // (reading 'stop')" -- found live, not guessed, chasing a real
        // console pageerror. Returning true (not false) still lets
        // destroy()'s own `this.ready.then(...)` release the real
        // Application/GL resources it created; only the listener wiring
        // is skipped.
        if (this.destroyed) return true;
        this.app.stage.addChild(this.world);
        // Behind world (addChildAt index 0), in screen space -- see this
        // field's own doc comment for why it's a stage child, not a world
        // child. eventMode 'none' matches every other non-interactive
        // layer here (PixiJS interaction disabled on all children,
        // the engine does its own hit testing via the stage's own handlers
        // below).
        this.gridSprite = new TilingSprite({ texture: this.gridDotTexture(), width: this.app.screen.width, height: this.app.screen.height });
        this.gridSprite.eventMode = "none";
        this.app.stage.addChildAt(this.gridSprite, 0);
        this.updateGrid();
        this.app.stage.eventMode = "static";
        this.app.stage.hitArea = this.app.screen;
        this.app.stage.on("pointerdown", (ev: FederatedPointerEvent) => this.onPointerDown(ev));
        this.app.stage.on("pointermove", (ev: FederatedPointerEvent) => this.onPointerMove(ev));
        this.app.stage.on("pointerup", (ev: FederatedPointerEvent) => this.onPointerUp(ev));
        this.app.stage.on("pointerupoutside", (ev: FederatedPointerEvent) => this.onPointerUp(ev));
        this.app.stage.on("pointerleave", () => this.events.emit("cursorMoved", null));
        // Native DOM listener, not a Pixi FederatedWheelEvent: simpler and
        // the only way to reliably preventDefault() page scroll.
        canvas.addEventListener("wheel", this.wheelHandler, { passive: false });
        // On window, not the canvas: PixiJS's canvas isn't a focusable
        // element by default, so a canvas-scoped listener would never fire
        // without an explicit tabindex + click-to-focus dance. Matches how
        // a real placement editor's shortcuts work regardless of which
        // part of the page has focus.
        window.addEventListener("keydown", this.keydownHandler);
        canvas.addEventListener("webglcontextlost", this.contextLostHandler, false);
        canvas.addEventListener("webglcontextrestored", this.contextRestoredHandler, false);
        return true;
      })
      .catch((err: unknown) => {
        console.error("PCBViewerEngine: PixiJS init failed", err);
        return false;
      });
  }

  connect(url: string): void {
    void this.ready.then((ok) => {
      if (!ok || this.destroyed) return;
      this.protocol = new ProtocolClient({
        onConnectionStateChanged: (state) => this.events.emit("connectionStateChanged", state),
        onBoardLoadMeta: (meta) => this.handleBoardLoadMeta(meta),
        onBuffer: (buf) => this.pendingBuffers.set(buf.bufferId, buf),
        onBoardLoadEnd: (docVersion) => this.handleBoardLoadEnd(docVersion),
        onControlFrame: (frame) => this.handleControlFrame(frame),
      });
      this.protocol.connect(url);
    });
  }

  private handleBoardLoadMeta(meta: BoardLoadMeta): void {
    this.meta = meta;
    this.writeAccess = meta.write_access;
    this.events.emit("leaseChanged", meta.write_access);
    this.pendingBuffers.clear();
    this.cameraInitialized = false; // a fresh/resynced board earns a fresh fit-to-view
    // A fresh BOARD_LOAD (initial attach, or RESYNC's follow-up) already
    // reflects every CREATE_TRACE/CREATE_VIA this session applied earlier
    // -- the objects are real (segment)/(via) nodes in the server's AST by
    // now, so view.Traces/view.Vias includes them in the binary buffer.
    // Keeping the old entries around would double-bake them. See
    // SessionSegment's doc comment for the real cost of this: those
    // objects' UUIDs are not recoverable from the buffer afterward, so a
    // resync silently forfeits the ability to select/edit/delete something
    // created earlier in the same session.
    this.sessionSegments.clear();
    this.sessionVias.clear();
    this.sessionGraphics.clear();
    this.sessionTexts.clear();
    if (
      this.selectedKind === "segment" ||
      this.selectedKind === "via" ||
      this.selectedKind === "graphic" ||
      this.selectedKind === "text"
    ) {
      this.selectedUuid = null;
      this.selectedKind = null;
      this.events.emit("selectionChanged", []);
    }
  }

  /** Requests a fresh BOARD_LOAD on the SAME still-open connection
   * (ProtocolClient.requestReload / ws.SessionRouter's own HandleMessage)
   * -- handleBoardLoadMeta already treats every session-created object as
   * "already real" once it's reflected in a fresh BOARD_LOAD (see its own
   * doc comment). Used after CREATE_ZONE/CREATE_FOOTPRINT specifically:
   * their real rendering depends on server-computed binary buffer data (a
   * triangulated zone fill; a footprint's pad/silk geometry, sliced from
   * the shared pads/silk buffers by index) that the ACK's own scalar
   * parameters can't provide -- unlike CREATE_TRACE/CREATE_VIA/
   * CREATE_GRAPHIC/CREATE_TEXT, whose bake inputs are exactly the scalars
   * the ACK already carries.
   *
   * An earlier draft disconnected and reconnected here (a fresh
   * ProtocolClient, exactly the same real bug the schematic engine's own
   * refreshFromServer doc comment describes and RELOAD was built to avoid
   * there first): the new ProtocolClient's seq counter restarts at 1,
   * colliding with session_commands' (project_id, seq) primary key against
   * the seq the very CREATE_FOOTPRINT/CREATE_ZONE that triggered this
   * reconnect had already logged -- caught by real browser verification,
   * not reasoning about the design alone: placing a footprint then
   * drawing a zone NACK'd "invalid_params" with a raw Postgres
   * unique-violation as its detail, every single time. RELOAD sidesteps
   * this exactly like the schematic side does: no new connection, no seq
   * reset, no lease touched at all. */
  private requestFreshBoardLoad(): void {
    this.protocol?.requestReload();
  }

  private handleBoardLoadEnd(docVersion: number): void {
    this.docVersion = docVersion;
    this.events.emit("docVersionChanged", docVersion);
    this.rebake();
  }

  private handleControlFrame(frame: ControlFrame): void {
    switch (frame.type) {
      case "ACK": {
        this.docVersion = frame.doc_version;
        this.events.emit("docVersionChanged", frame.doc_version);
        const hadPendingRollback = this.pendingRollbacks.delete(frame.seq);
        // A duplicateUuids send (Ctrl+C/V/D) tracked this seq -- the ACK's
        // target_uuid is the new copy's real identity, and (since the
        // backend resolves DUPLICATE_OBJECT's own ACK to the resulting
        // object's real CREATE_*-shaped action, not an echo of the
        // request) frame.action already tells us its kind. Select it now,
        // before the render branches below run, so their rebake() picks
        // up the new selection highlight for free.
        if (this.pendingDuplicateSeqs.delete(frame.seq) && frame.target_uuid && frame.action) {
          const kind = kindForCreateAction(frame.action);
          if (kind === "footprint") {
            this.selectedUuids.set(frame.target_uuid, "footprint");
            this.selectedUuid = frame.target_uuid;
            this.selectedKind = "footprint";
            this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
          } else if (kind) {
            this.selectedUuids.clear();
            this.selectedUuid = frame.target_uuid;
            this.selectedKind = kind;
            this.events.emit("selectionChanged", [frame.target_uuid]);
          }
        }
        // CREATE_ZONE/CREATE_FOOTPRINT need a fresh BOARD_LOAD to render
        // correctly -- see requestFreshBoardLoad's doc comment. Checked
        // before the generic apply-and-rebake path below since there is
        // nothing useful to apply locally for either.
        if (frame.action === "CREATE_ZONE" || frame.action === "CREATE_FOOTPRINT") {
          this.requestFreshBoardLoad();
          break;
        }
        // MOVE/ROTATE/FLIP already applied their own result optimistically
        // (moveSelectedMany/rotateSelected/flipSelected set a pendingRollbacks
        // entry for exactly the seq this ACK answers); re-applying it here
        // would just be a harmless no-op, but doing it unconditionally would
        // double the rebake on every drag. UNDO/REDO never applied anything
        // -- this is their only chance to actually update the rendered board.
        if (!hadPendingRollback && frame.target_uuid && frame.action) {
          this.applyPatchToLocalMeta(frame.target_uuid, frame.action, frame.parameters ?? {});
          this.rebake();
        }
        break;
      }
      case "PATCH":
        this.docVersion = frame.doc_version;
        this.events.emit("docVersionChanged", frame.doc_version);
        if (frame.action === "CREATE_ZONE" || frame.action === "CREATE_FOOTPRINT") {
          this.requestFreshBoardLoad();
          break;
        }
        this.applyPatchToLocalMeta(frame.target_uuid, frame.action, frame.parameters);
        this.rebake();
        break;
      case "NACK":
        console.warn("PCBViewerEngine: server frame", frame);
        this.events.emit("mutationRejected", { reason: frame.reason, detail: frame.detail });
        this.rollbackIfPending(frame.seq);
        break;
      case "RESYNC":
      case "ERROR":
        console.warn("PCBViewerEngine: server frame", frame);
        break;
      case "LEASE":
        this.writeAccess = frame.write_access;
        this.events.emit("leaseChanged", frame.write_access);
        break;
      case "SAVED":
        break;
    }
  }

  /** Undoes moveSelectedMany/rotateSelected/flipSelected's optimistic local
   * apply ("NACK rolls back to pre-drag transform") for whichever ONE
   * footprint this NACK's seq answers -- other footprints from the same
   * multi-drag gesture with their own still-pending seq are untouched. */
  private rollbackIfPending(nackSeq: number): void {
    const rollback = this.pendingRollbacks.get(nackSeq);
    if (!rollback || !this.meta) return;
    this.pendingRollbacks.delete(nackSeq);
    const fp = this.meta.footprints.find((f) => f.uuid === rollback.uuid);
    if (fp) {
      // Only a flip's optimistic apply touches decodedPads/decodedSilk/
      // decodedCourtyard (via applyFlipTransform's mirrorFootprintGeometry
      // call) -- move/rotate never change `flipped`, so this only
      // re-mirrors when undoing a flip specifically, restoring the
      // pre-flip local geometry.
      const undoingAFlip = fp.flipped !== rollback.flipped;
      if (!undoingAFlip) turnFootprintTo(fp, this.decodedPads, rollback.pos[2]);
      fp.pos = rollback.pos;
      fp.layer = rollback.layer;
      fp.flipped = rollback.flipped;
      if (undoingAFlip) mirrorFootprintGeometry(fp, this.decodedPads, this.decodedSilk, this.decodedCourtyard);
    }
    this.rebake();
  }

  /** Whether uuid already has a move/rotate/flip in flight -- moveSelectedMany/
   * rotateSelected/flipSelected each refuse to start a new gesture against a
   * uuid that's already pending, which is what actually keeps a single
   * uuid's rollback data from being silently overwritten by a second
   * gesture on the SAME object before the first's ACK/NACK returns (a
   * pending mutation on a DIFFERENT uuid doesn't block this one). */
  private isPendingFor(uuid: string): boolean {
    for (const r of this.pendingRollbacks.values()) {
      if (r.uuid === uuid) return true;
    }
    return false;
  }

  /** Applies KiCad's FLIP_COMPONENT transform to local footprint metadata
   * AND its cached pad/silk/courtyard geometry (backend/internal/kicad/
   * flip.go, verified against real KiCad 7.0.11 source): x/y unchanged,
   * angle -> 180 - angle, layer swaps F.* <-> B.*, and
   * mirrorFootprintGeometry (bake.ts) mirrors decodedPads/decodedSilk/
   * decodedCourtyard over this footprint's own pad_range/silk_range/
   * courtyard_range so rendering AND real-layer hit-test gating are correct
   * immediately, not just after a fresh BOARD_LOAD (see
   * mirrorFootprintGeometry's own doc comment for why silk/courtyard's real
   * per-segment layerMask must be flipped too, not just position). */
  private applyFlipTransform(fp: FootprintMeta): void {
    fp.pos = [fp.pos[0], fp.pos[1], 180 - fp.pos[2]];
    fp.flipped = !fp.flipped;
    if (fp.layer.startsWith("F.")) fp.layer = "B." + fp.layer.slice(2);
    else if (fp.layer.startsWith("B.")) fp.layer = "F." + fp.layer.slice(2);
    mirrorFootprintGeometry(fp, this.decodedPads, this.decodedSilk, this.decodedCourtyard);
  }

  /** Applies a server-reported mutation result (from a PATCH, or from an
   * ACK that had no optimistic apply of its own -- see handleControlFrame)
   * to local state: footprint metadata for MOVE/ROTATE/FLIP (unchanged from
   * Phase 1), and sessionSegments/sessionVias/meta.footprints for the
   * object lifecycle protocol's other actions (CREATE_TRACE/CREATE_VIA/
   * DELETE_OBJECT/EDIT_OBJECT) -- the same "no other way to know what changed" situation
   * Phase 1 already solved for UNDO/REDO, extended to
   * creation/deletion/field-edits. action disambiguates
   * {} (FLIP_COMPONENT carries no parameters) from "nothing happened". */
  private applyPatchToLocalMeta(targetUuid: string, action: Action, parameters: unknown): void {
    switch (action) {
      case "MOVE_COMPONENT":
      case "ROTATE_COMPONENT":
      case "FLIP_COMPONENT": {
        if (!this.meta) return;
        const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
        if (!fp) return;
        const p = parameters as { x?: number; y?: number; angle?: number };
        if (action === "MOVE_COMPONENT" && p.x !== undefined && p.y !== undefined) {
          fp.pos = [p.x, p.y, fp.pos[2]];
        } else if (action === "ROTATE_COMPONENT" && p.angle !== undefined) {
          turnFootprintTo(fp, this.decodedPads, p.angle);
        } else if (action === "FLIP_COMPONENT") {
          this.applyFlipTransform(fp);
        }
        break;
      }
      case "CREATE_TRACE": {
        const p = parameters as CreateTraceParams;
        this.sessionSegments.set(targetUuid, {
          x1: p.start_x,
          y1: p.start_y,
          x2: p.end_x,
          y2: p.end_y,
          width: p.width,
          netId: p.net,
          layerMask: segmentLayerMaskFor(p.layer),
          uuid: targetUuid,
          layer: p.layer,
        });
        break;
      }
      case "CREATE_VIA": {
        const p = parameters as CreateViaParams;
        this.sessionVias.set(targetUuid, {
          x: p.x,
          y: p.y,
          diameter: p.size,
          drill: p.drill,
          netId: p.net,
          layerMask: viaLayerMaskFor(p.layer1, p.layer2),
          uuid: targetUuid,
          layer1: p.layer1,
          layer2: p.layer2,
        });
        break;
      }
      case "CREATE_GRAPHIC": {
        const p = parameters as CreateGraphicParams;
        this.sessionGraphics.set(targetUuid, {
          x1: p.start_x,
          y1: p.start_y,
          x2: p.end_x,
          y2: p.end_y,
          width: p.width,
          kind: 1, // real "gr_line" kind -- this tool never creates a gr_arc
        });
        break;
      }
      case "CREATE_TEXT": {
        const p = parameters as CreateTextParams;
        this.sessionTexts.set(targetUuid, {
          text: p.text,
          at: [p.x, p.y, p.angle ?? 0],
          height: p.height,
          thickness: p.thickness,
          layer: p.layer,
          mirror: p.layer.startsWith("B."),
        });
        break;
      }
      case "DELETE_OBJECT": {
        const wasSegment = this.sessionSegments.delete(targetUuid);
        const wasVia = !wasSegment && this.sessionVias.delete(targetUuid);
        const wasGraphic = !wasSegment && !wasVia && this.sessionGraphics.delete(targetUuid);
        const wasText = !wasSegment && !wasVia && !wasGraphic && this.sessionTexts.delete(targetUuid);
        let wasFootprint = false;
        if (!wasSegment && !wasVia && !wasGraphic && !wasText && this.meta) {
          const idx = this.meta.footprints.findIndex((f) => f.uuid === targetUuid);
          if (idx >= 0) {
            this.meta.footprints.splice(idx, 1);
            wasFootprint = true;
          }
        }
        if (!wasSegment && !wasVia && !wasGraphic && !wasText && !wasFootprint) {
          // Not a locally-tracked kind -- almost certainly a zone (this
          // first cut has no canvas selection/tracking for those at all,
          // see SelectedKind's doc comment), so there is nothing local to
          // remove. A reconnect is the only way to reflect its removal
          // (e.g. an UNDO of a CREATE_ZONE, reported as DELETE_OBJECT the
          // same way TestCreateTraceThenUndoThenRedoOverTheWire documents
          // for traces).
          this.requestFreshBoardLoad();
          return;
        }
        {
          const wasInMultiSelection = this.selectedUuids.delete(targetUuid);
          const wasPrimary = this.selectedUuid === targetUuid;
          if (wasPrimary) {
            const remaining = [...this.selectedUuids.keys()];
            const last = remaining.at(-1) ?? null;
            this.selectedUuid = last;
            this.selectedKind = last ? "footprint" : null;
          }
          if (wasInMultiSelection || wasPrimary) {
            this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
          }
        }
        break;
      }
      case "EDIT_OBJECT": {
        const p = parameters as EditObjectParams;
        const seg = this.sessionSegments.get(targetUuid);
        if (seg && p.width !== undefined) seg.width = p.width;
        const via = this.sessionVias.get(targetUuid);
        if (via) {
          if (p.size !== undefined) via.diameter = p.size;
          if (p.drill !== undefined) via.drill = p.drill;
        }
        const graphic = this.sessionGraphics.get(targetUuid);
        if (graphic && p.width !== undefined) graphic.width = p.width;
        const text = this.sessionTexts.get(targetUuid);
        if (text) {
          if (p.text !== undefined) text.text = p.text;
          if (p.height !== undefined) text.height = p.height;
          if (p.thickness !== undefined) text.thickness = p.thickness;
        }
        break;
      }
      case "SET_LOCKED": {
        const p = parameters as SetLockedParams;
        const fp = this.meta?.footprints.find((f) => f.uuid === targetUuid);
        if (fp) fp.locked = p.locked;
        break;
      }
    }
  }

  private roleBuffer(
    role: "traces" | "vias" | "pads" | "silk" | "graphics" | "arcs" | "courtyard",
  ): DecodedBuffer | undefined {
    const id = this.meta?.buffers.find((b) => b.role === role)?.id;
    return id !== undefined ? this.pendingBuffers.get(id) : undefined;
  }

  private rebake(): void {
    if (!this.meta) return;
    this.world.removeChildren();
    // removeChildren() above already dropped every child below from the
    // scene graph -- these resets just drop this engine's own stale
    // references to them.
    this.markersLayer = null;
    this.tracesFrontLayer = null;
    this.tracesBackLayer = null;
    this.tracesBothLayer = null;
    this.viasFrontLayer = null;
    this.viasBackLayer = null;
    this.viasBothLayer = null;
    this.arcsFrontLayer = null;
    this.padsFrontLayer = null;
    this.padsBackLayer = null;
    this.padsBothLayer = null;
    this.silkFrontLayer = null;
    this.silkBackLayer = null;
    this.silkFrontTextLayer = null;
    this.silkBackTextLayer = null;
    this.courtyardFrontLayer = null;
    this.courtyardBackLayer = null;
    this.otherTextLayer = null;
    this.selectionLayer = null;
    this.edgeCutsLayer = null;
    // zoneLayer (and its zoneFrontGroup/zoneBackGroup children) is
    // deliberately NOT reset here -- see addOrRebuildZoneLayer.
    this.ratsnestLayer = null;

    const tracesBuf = this.roleBuffer("traces");
    const viasBuf = this.roleBuffer("vias");
    const padsBuf = this.roleBuffer("pads");
    const silkBuf = this.roleBuffer("silk");
    const graphicsBuf = this.roleBuffer("graphics");
    const arcsBuf = this.roleBuffer("arcs");
    const courtyardBuf = this.roleBuffer("courtyard");
    this.decodedPads = padsBuf ? parsePads(padsBuf) : [];
    this.decodedSilk = silkBuf ? parseSilk(silkBuf) : [];
    this.decodedCourtyard = courtyardBuf ? parseCourtyard(courtyardBuf) : [];

    // Board outline first (outline/zones under copper).
    // Session-created graphics (CREATE_GRAPHIC) are merged in the same
    // way session-created traces/vias are below -- see that comment.
    const graphics = [...(graphicsBuf ? parseGraphics(graphicsBuf) : []), ...this.sessionGraphics.values()];
    if (graphics.length > 0) {
      this.edgeCutsLayer = bakeGraphics(graphics);
      this.world.addChild(this.edgeCutsLayer);
    }
    this.addOrRebuildZoneLayer();
    // Session-created segments/vias (the object lifecycle protocol) are
    // never part of the server-sent buffer -- CREATE_TRACE/CREATE_VIA's ACK
    // doesn't trigger a fresh BOARD_LOAD -- so they're merged in here on
    // every bake, on top of whatever the buffer decodes to.
    const traces = [
      ...(tracesBuf ? parseTraces(tracesBuf, this.meta.trace_uuids) : []),
      ...this.sessionSegments.values(),
    ];
    const vias = [...(viasBuf ? parseVias(viasBuf, this.meta.via_uuids) : []), ...this.sessionVias.values()];
    this.decodedTraces = traces;
    this.decodedVias = vias;

    // Real-layer visibility's per-side copper split (realLayers.ts's
    // copperBucketForMask) -- traces/vias partition their own input arrays
    // (cheap, and bakeTraces/bakeVias stay unchanged); pads can't (see
    // rebakeGeometry's own doc comment for why pad_range indexing forbids
    // it), so bakeFootprintGeometry takes a bucket param instead.
    const tracesByBucket = partitionByCopperBucket(traces);
    if (tracesByBucket.front.length > 0) {
      this.tracesFrontLayer = bakeTraces(tracesByBucket.front, this.highlightedNetId);
      this.world.addChild(this.tracesFrontLayer);
    }
    if (tracesByBucket.back.length > 0) {
      this.tracesBackLayer = bakeTraces(tracesByBucket.back, this.highlightedNetId);
      this.world.addChild(this.tracesBackLayer);
    }
    if (tracesByBucket.both.length > 0) {
      this.tracesBothLayer = bakeTraces(tracesByBucket.both, this.highlightedNetId);
      this.world.addChild(this.tracesBothLayer);
    }

    const viasByBucket = partitionByCopperBucket(vias);
    if (viasByBucket.front.length > 0) {
      this.viasFrontLayer = bakeVias(viasByBucket.front, undefined, this.highlightedNetId);
      this.world.addChild(this.viasFrontLayer);
    }
    if (viasByBucket.back.length > 0) {
      this.viasBackLayer = bakeVias(viasByBucket.back, undefined, this.highlightedNetId);
      this.world.addChild(this.viasBackLayer);
    }
    if (viasByBucket.both.length > 0) {
      this.viasBothLayer = bakeVias(viasByBucket.both, undefined, this.highlightedNetId);
      this.world.addChild(this.viasBothLayer);
    }

    const arcs: CopperArc[] = arcsBuf ? parseArcs(arcsBuf) : [];
    if (arcs.length > 0) {
      // Every arc lands under F.Cu unconditionally -- see bakeArcs's own
      // doc comment (no per-segment layer data exists to classify against).
      this.arcsFrontLayer = bakeArcs(arcs, undefined, this.highlightedNetId);
      this.world.addChild(this.arcsFrontLayer);
    }

    this.rebakeGeometry();
    this.rebakeSilk();
    this.rebakeMarkers();
    this.rebakeCourtyard();

    this.silkFrontTextLayer = new Container();
    this.silkBackTextLayer = new Container();
    this.otherTextLayer = new Container();
    for (const t of bakeFootprintText(this.meta.footprints, "F.SilkS")) this.silkFrontTextLayer.addChild(t);
    for (const t of bakeFootprintText(this.meta.footprints, "B.SilkS")) this.silkBackTextLayer.addChild(t);
    // Session-created text (CREATE_TEXT) merged the same way as
    // session-created graphics above.
    const boardTexts = [...this.meta.board_texts, ...this.sessionTexts.values()];
    for (const t of bakeBoardText(boardTexts, "F.SilkS")) this.silkFrontTextLayer.addChild(t);
    for (const t of bakeBoardText(boardTexts, "B.SilkS")) this.silkBackTextLayer.addChild(t);
    for (const t of bakeBoardText(boardTexts, "Other")) this.otherTextLayer.addChild(t);
    this.world.addChild(this.silkFrontTextLayer, this.silkBackTextLayer, this.otherTextLayer);

    // Ratsnest (docs/architecture/frontend-rendering-and-ui.md's "The
    // coppertop redesign"): drawn over copper/footprints
    // so it's visible while dragging, but under the selection highlight
    // below. Recomputed here, at rebake's own cadence, alongside the same
    // traces/vias/arcs/decodedPads it reads.
    const ratsnest = computeRatsnest(
      this.meta.footprints,
      this.decodedPads,
      traces,
      arcs,
      vias,
      this.meta.nets,
      this.ratsnestMode,
      this.highlightedNetId,
    );
    this.incompleteRatsnestNetCount = ratsnest.incompleteNetIds.size;
    this.events.emit("ratsnestChanged", this.incompleteRatsnestNetCount);
    if (ratsnest.edges.length > 0) {
      this.ratsnestLayer = bakeRatsnest(ratsnest.edges, this.highlightedNetId);
      this.world.addChild(this.ratsnestLayer);
    }

    // Topmost: the selection highlight should read clearly over everything.
    this.rebakeSelectionHighlight();
    this.applyRealLayerVisibility();
    this.rebuildHitGrid();

    this.events.emit("liveViolationsChanged", runPcbLiveChecks(this.meta.footprints, this.decodedPads));

    // Only the first bake of a given board gets auto-fit; a mutation's
    // rebake (moveSelected, PATCH, NACK rollback) must never reset the
    // user's own pan/zoom. fitToView() itself sets cameraInitialized once
    // it actually produces a usable fit -- see its own doc comment for why
    // this can't just be set unconditionally here.
    if (!this.cameraInitialized) {
      this.fitToView();
    }
  }

  /**
   * Zone fill geometry is expensive to triangulate -- the large corpus
   * board's inner-copper-layer pours run to 100k+ vertices each --
   * but, unlike every other baked layer, it never changes for the life of
   * a session: Phase 1 has no zone/trace editing and the server never
   * recomputes fills mid-session. So zoneLayer is built once per
   * BoardLoadMeta (identified by its own `zones` array identity, which
   * only changes on a fresh BOARD_LOAD/RESYNC -- see handleBoardLoadMeta)
   * and simply re-attached to the world on every other rebake() (a move/
   * rotate/flip/undo/redo/PATCH), instead of re-triangulating ~1M
   * triangles on every single edit. The (initially empty) container is
   * added to the world immediately so outline/traces/footprints/etc. paint
   * without waiting on it; bakeZoneFillsChunked fills it in over several
   * frames.
   */
  private addOrRebuildZoneLayer(): void {
    if (!this.meta) return;
    // An empty Container contributes a degenerate (0, 0, 0, 0) bound to
    // this.world.getLocalBounds() -- fitToView() unions every child's
    // bounds, so an always-present empty zoneLayer silently pins the fit to
    // include world-origin (0, 0) even when nothing on the board is
    // anywhere near it, badly distorting the zoom on any board with zero
    // zones (i.e. almost every board, most of the time). Caught from a real
    // fitToView() call that reported bounds starting at (0, 0) with a
    // single footprint's own real bbox nowhere near there. Only a board
    // with at least one real zone needs this layer attached at all.
    if (this.meta.zones.length === 0) {
      this.zoneLayer = null;
      this.zoneFrontGroup = null;
      this.zoneBackGroup = null;
      this.zoneBakeSource = this.meta.zones;
      return;
    }
    if (this.zoneLayer && this.zoneBakeSource === this.meta.zones) {
      this.world.addChild(this.zoneLayer);
      return;
    }
    this.zoneBakeSource = this.meta.zones;
    const layer = new Container();
    const front = new Container();
    const back = new Container();
    layer.addChild(front, back);
    this.zoneLayer = layer;
    this.zoneFrontGroup = front;
    this.zoneBackGroup = back;
    this.world.addChild(layer);
    const generation = ++this.zoneBakeGeneration;
    void bakeZoneFillsChunked({ front, back }, this.meta.zones, this.pendingBuffers, {
      shouldContinue: () => generation === this.zoneBakeGeneration,
    }).catch((err: unknown) => {
      console.error("PCBViewerEngine: zone bake failed", err);
    });
  }

  /** Sidebar layers-panel entry point: toggles one real KiCad layer
   * (realLayers.ts's RealLayerId) on or off. Applied immediately, without a
   * full rebake -- just a `.visible` flip on the already-baked Graphics/
   * Containers, plus a hit-grid-only rebuild (rebuildHitGrid) so
   * selectability updates in lockstep with what's actually drawn. Hiding a
   * layer also makes its objects unselectable (locked product decision) --
   * see hittest.ts's real-layer gating. */
  setRealLayerVisible(id: RealLayerId, visible: boolean): void {
    this.realLayerVisibility[id] = visible;
    this.applyRealLayerVisibility();
    this.rebuildHitGrid();
  }

  /** Anchor Markers' own always-independent toggle -- confirmed engine-only
   * debug aid, not a real KiCad layer, so it's deliberately not part of
   * realLayerVisibility/RealLayerId, and (unlike setRealLayerVisible) never
   * gates selection -- a marker is a debug aid over an already-selectable
   * footprint, not a layer real-layer visibility governs. */
  setMarkersVisible(visible: boolean): void {
    this.markersVisible = visible;
    this.applyRealLayerVisibility();
  }

  /** Every RealLayerId currently toggled off -- rebuildHitGrid's own input,
   * and the only thing setRealLayerVisible needs to recompute (a plain
   * Record->Set projection of realLayerVisibility, not stored as a set
   * directly since the panel/engine API is naturally keyed by RealLayerId
   * for individual toggles). */
  private hiddenRealLayers(): Set<RealLayerId> {
    const hidden = new Set<RealLayerId>();
    for (const row of REAL_LAYER_ROWS) {
      if (!this.realLayerVisibility[row.id]) hidden.add(row.id);
    }
    return hidden;
  }

  /**
   * Rebuilds just the hit-test grid from the currently-decoded board state
   * and realLayerVisibility, without a full rebake() -- called from
   * rebake() itself (unchanged cadence) AND from setRealLayerVisible
   * (replacing what would otherwise need a full rebake just to update
   * selectability). buildHitGrid is a cheap linear walk with no
   * triangulation/draw calls -- the same cost class already paid on every
   * single drag/rotate/flip's post-mutation hit-grid rebuild via rebake(),
   * not a new per-frame cost (visibility toggles are a one-off user action,
   * not a per-frame gesture, matching this project's own performance
   * philosophy).
   */
  private rebuildHitGrid(): void {
    if (!this.meta) return;
    const hitGridResult = buildHitGrid(
      this.meta.footprints,
      this.decodedPads,
      this.decodedSilk,
      this.decodedCourtyard,
      this.sessionSegments,
      this.sessionVias,
      this.sessionGraphics,
      this.sessionTexts,
      this.hiddenRealLayers(),
    );
    this.hitGrid = hitGridResult.grid;
    this.hitGridEntries = hitGridResult.entries;
  }

  private applyRealLayerVisibility(): void {
    const v = this.realLayerVisibility;
    // OQ-5's "either F.Cu or B.Cu" rule for inner-copper/through-hole
    // objects (realLayers.ts's copperBucketForMask) -- one shared boolean
    // so the "both" bucket's own visibility can't drift from the rule
    // copperGroupsForMask expresses for hit-test gating (engine.ts's
    // buildHitGrid uses the same function).
    const eitherCopperVisible = v["F.Cu"] || v["B.Cu"];
    if (this.tracesFrontLayer) this.tracesFrontLayer.visible = v["F.Cu"];
    if (this.tracesBackLayer) this.tracesBackLayer.visible = v["B.Cu"];
    if (this.tracesBothLayer) this.tracesBothLayer.visible = eitherCopperVisible;
    if (this.viasFrontLayer) this.viasFrontLayer.visible = v["F.Cu"];
    if (this.viasBackLayer) this.viasBackLayer.visible = v["B.Cu"];
    if (this.viasBothLayer) this.viasBothLayer.visible = eitherCopperVisible;
    // Every arc is bucketed under F.Cu unconditionally (bakeArcs's own doc
    // comment -- no per-segment layer data exists to classify against).
    if (this.arcsFrontLayer) this.arcsFrontLayer.visible = v["F.Cu"];
    if (this.padsFrontLayer) this.padsFrontLayer.visible = v["F.Cu"];
    if (this.padsBackLayer) this.padsBackLayer.visible = v["B.Cu"];
    if (this.padsBothLayer) this.padsBothLayer.visible = eitherCopperVisible;
    if (this.silkFrontLayer) this.silkFrontLayer.visible = v["F.SilkS"];
    if (this.silkBackLayer) this.silkBackLayer.visible = v["B.SilkS"];
    if (this.silkFrontTextLayer) this.silkFrontTextLayer.visible = v["F.SilkS"];
    if (this.silkBackTextLayer) this.silkBackTextLayer.visible = v["B.SilkS"];
    if (this.courtyardFrontLayer) this.courtyardFrontLayer.visible = v["F.CrtYd"];
    if (this.courtyardBackLayer) this.courtyardBackLayer.visible = v["B.CrtYd"];
    if (this.edgeCutsLayer) this.edgeCutsLayer.visible = v["Edge.Cuts"];
    if (this.otherTextLayer) this.otherTextLayer.visible = v["Other"];
    // Zone fills: an inner-layer zone's mesh was appended into BOTH
    // zoneFrontGroup and zoneBackGroup at bake time (zones.ts's
    // classifyZoneLayer "both" case), so each group's own F.Cu/B.Cu
    // visibility already gives it the correct "either" behavior with no
    // extra bucket needed here (unlike copper's alpha-dimming concern,
    // zone fills are never net-highlight-dimmed -- see
    // bakeZoneFillsChunked's own doc comment).
    if (this.zoneFrontGroup) this.zoneFrontGroup.visible = v["F.Cu"];
    if (this.zoneBackGroup) this.zoneBackGroup.visible = v["B.Cu"];
    if (this.markersLayer) this.markersLayer.visible = this.markersVisible;
  }

  /** Sidebar nets-panel entry point: highlights one net (dimming everything
   * else) or clears the highlight (null). A full rebake is the simplest
   * correct way to re-apply the dim/highlight split across traces/vias/
   * arcs/pads; net clicks are an infrequent user action, not a per-frame
   * one, so this doesn't need the lighter-weight partial-rebake treatment
   * a drag does. */
  setHighlightedNet(netId: number | null): void {
    this.highlightedNetId = netId;
    this.rebake();
  }

  /** Sidebar layers-panel entry point (Ratsnest section: All/Selected
   * net/Off). "selected" uses whatever setHighlightedNet last set --
   * changing the highlight already triggers its own rebake() above, so
   * switching modes is the only case that needs one here. */
  setRatsnestMode(mode: RatsnestMode): void {
    this.ratsnestMode = mode;
    this.rebake();
  }

  /** Sidebar layers-panel entry point (Ratsnest section's "Incomplete
   * nets" count). Refreshed every rebake(), read on docVersionChanged --
   * the same plain-getter pattern boardMeta already uses. */
  getIncompleteRatsnestNetCount(): number {
    return this.incompleteRatsnestNetCount;
  }

  /** Sidebar layers-panel entry point: shows/hides the alignment grid.
   * A `.visible` flip on the TilingSprite, same immediacy as
   * setRealLayerVisible -- no rebake needed, the grid doesn't depend on board
   * content. */
  setGridVisible(visible: boolean): void {
    this.gridVisible = visible;
    if (this.gridSprite) this.gridSprite.visible = visible;
  }

  /** A single dot rendered once via generateTexture and tiled by
   * gridSprite -- one draw call regardless of zoom/pan, unlike drawing a
   * Graphics circle per visible grid point (which at a dense zoom level
   * over a large board would mean thousands of draw calls per camera
   * move, exactly the kind of cost the hit-test grid and the chunked zone
   * triangulation elsewhere in this file exist to avoid). */
  private gridDotTexture(): Texture {
    if (!this.gridTexture) {
      // A plain 2D canvas bitmap, not renderer.generateTexture() from a
      // Graphics object -- generateTexture's RenderTexture result read
      // back correct pixels via renderer.extract.pixels() (verified) but
      // still rendered as fully invisible once handed to a TilingSprite, a
      // RenderTexture-specific quirk (premultiplied-alpha or UV-orientation
      // mismatch between how extract reads it back and how the tiling
      // shader samples it) not worth chasing further when a static bitmap
      // sidesteps it entirely and is the more common technique for a fixed,
      // never-redrawn repeating tile anyway.
      const TILE_PX = 32;
      const canvas = document.createElement("canvas");
      canvas.width = TILE_PX;
      canvas.height = TILE_PX;
      const ctx = canvas.getContext("2d")!;
      ctx.fillStyle = `#${KICAD_THEME.grid.toString(16).padStart(6, "0")}`;
      ctx.beginPath();
      ctx.arc(TILE_PX / 2, TILE_PX / 2, 1.1, 0, Math.PI * 2);
      ctx.fill();
      this.gridTexture = Texture.from(canvas);
      this.gridTexture.source.addressMode = "repeat";
    }
    return this.gridTexture;
  }

  /**
   * Recomputes the grid's tile scale/offset from the current camera
   * (world.scale/world.position) -- called after every pan/zoom/fit, never
   * from rebake() (the grid is camera-driven, not board-content-driven;
   * see gridSprite's own field doc comment for why it isn't a world
   * child at all). Spacing adapts to zoom (grid.ts's pickGridSpacingMm) so
   * it never renders as a dense, useless smear when zoomed out over a
   * whole board, or as sparse specks zoomed in past the base 0.1mm snap
   * step.
   */
  private updateGrid(): void {
    if (!this.gridSprite) return;
    const screen = this.app.screen;
    this.gridSprite.width = screen.width;
    this.gridSprite.height = screen.height;
    if (!this.gridVisible || this.world.scale.x <= 0) return;

    const TILE_PX = 32;
    const spacingMm = pickGridSpacingMm(this.world.scale.x, this.routingGridMm);
    const spacingPx = spacingMm * this.world.scale.x;
    this.gridSprite.tileScale.set(spacingPx / TILE_PX);
    this.gridSprite.tilePosition.set(
      positiveMod(this.world.position.x, spacingPx),
      positiveMod(this.world.position.y, spacingPx),
    );
  }

  /**
   * (Re)draws the real pad geometry layers (front/back/both buckets),
   * optionally excluding one footprint -- the other half of a drag lift,
   * alongside rebakeSilk/rebakeMarkers/rebakeCourtyard below. Uses the pads
   * already decoded by the last rebake() rather than re-decoding the raw
   * buffer on every drag frame.
   *
   * Pads specifically (unlike traces/vias, see partitionByCopperBucket)
   * can't be split by partitioning an upstream array: a footprint's pads
   * are addressed by one pad_range slice into the shared board-wide pads
   * array, and every other pad lookup (computeFootprintBBox,
   * mirrorFootprintGeometry, footprintRelevantLayers) relies on that range
   * staying valid -- splitting the array by bucket first would break it.
   * bakeFootprintGeometry's own bucket param filters per-pad instead, so
   * this calls it three times over the SAME full pads array.
   */
  private rebakeGeometry(excludeUuids?: ReadonlySet<string>): void {
    if (!this.meta) return;
    if (this.padsFrontLayer) this.world.removeChild(this.padsFrontLayer);
    if (this.padsBackLayer) this.world.removeChild(this.padsBackLayer);
    if (this.padsBothLayer) this.world.removeChild(this.padsBothLayer);
    this.padsFrontLayer = bakeFootprintGeometry(
      this.meta.footprints,
      this.decodedPads,
      "F.Cu",
      excludeUuids,
      this.highlightedNetId,
    );
    this.padsBackLayer = bakeFootprintGeometry(
      this.meta.footprints,
      this.decodedPads,
      "B.Cu",
      excludeUuids,
      this.highlightedNetId,
    );
    this.padsBothLayer = bakeFootprintGeometry(
      this.meta.footprints,
      this.decodedPads,
      "both",
      excludeUuids,
      this.highlightedNetId,
    );
    this.world.addChild(this.padsFrontLayer, this.padsBackLayer, this.padsBothLayer);
  }

  /**
   * (Re)draws the real footprint silk layers (front/back), optionally
   * excluding one footprint -- same drag-lift role as rebakeGeometry, split
   * out now that silk has its own independent F.SilkS/B.SilkS visibility
   * toggle rather than being bundled into "footprint geometry" (see
   * bakeFootprintGeometry's own updated doc comment). Silk has no "both"
   * bucket -- see silkFrontLayer's own field doc comment.
   */
  private rebakeSilk(excludeUuids?: ReadonlySet<string>): void {
    if (!this.meta) return;
    if (this.silkFrontLayer) this.world.removeChild(this.silkFrontLayer);
    if (this.silkBackLayer) this.world.removeChild(this.silkBackLayer);
    this.silkFrontLayer = bakeFootprintSilk(this.meta.footprints, this.decodedSilk, "F.SilkS", excludeUuids);
    this.silkBackLayer = bakeFootprintSilk(this.meta.footprints, this.decodedSilk, "B.SilkS", excludeUuids);
    this.world.addChild(this.silkFrontLayer, this.silkBackLayer);
  }

  /**
   * (Re)draws the footprint-marker layer, optionally excluding some
   * footprints -- the "remove from the baked layer" half of a drag lift.
   * Never touches the camera (fitToView), unlike rebake(), so it's
   * safe to call mid-drag without the view jumping.
   */
  private rebakeMarkers(excludeUuids?: ReadonlySet<string>): void {
    if (!this.meta) return;
    if (this.markersLayer) this.world.removeChild(this.markersLayer);
    const footprints = excludeUuids
      ? this.meta.footprints.filter((f) => !excludeUuids.has(f.uuid))
      : this.meta.footprints;
    this.markersLayer = bakeFootprintMarkers(footprints);
    this.world.addChild(this.markersLayer);
  }

  /** (Re)draws every footprint's real courtyard polygon (front/back),
   * optionally excluding some -- same drag-lift exclusion pattern as
   * rebakeGeometry/rebakeSilk/rebakeMarkers, so an actively-dragged
   * footprint's outline doesn't lag behind its moving geometry mid-drag (it
   * simply isn't drawn until the drag ends and the next rebake() picks it
   * back up at its new position, same as the origin marker already behaves
   * during a drag). */
  private rebakeCourtyard(excludeUuids?: ReadonlySet<string>): void {
    if (!this.meta) return;
    if (this.courtyardFrontLayer) this.world.removeChild(this.courtyardFrontLayer);
    if (this.courtyardBackLayer) this.world.removeChild(this.courtyardBackLayer);
    this.courtyardFrontLayer = bakeFootprintCourtyard(this.meta.footprints, this.decodedCourtyard, "F.CrtYd", excludeUuids);
    this.courtyardBackLayer = bakeFootprintCourtyard(this.meta.footprints, this.decodedCourtyard, "B.CrtYd", excludeUuids);
    this.world.addChild(this.courtyardFrontLayer, this.courtyardBackLayer);
  }

  /** (Re)draws every selected object's highlight outline into one shared
   * Container, or clears it if nothing is selected (or every selected
   * object is being excluded, e.g. mid-drag -- see rebakeCourtyard's doc
   * comment for why that lag is acceptable rather than updated every
   * pointermove). Footprints come from selectedUuids (multi-select is
   * footprint-only, see its own doc comment); a non-footprint single
   * selection (segment/via/graphic/text) is still driven by
   * selectedUuid/selectedKind, since it's never in selectedUuids at all. */
  private rebakeSelectionHighlight(excludeUuids?: ReadonlySet<string>): void {
    if (this.selectionLayer) {
      this.world.removeChild(this.selectionLayer);
      this.selectionLayer = null;
    }
    const container = new Container();
    let any = false;

    if (this.meta) {
      for (const uuid of this.selectedUuids.keys()) {
        if (excludeUuids?.has(uuid)) continue;
        const fp = this.meta.footprints.find((f) => f.uuid === uuid);
        if (!fp) continue;
        container.addChild(bakeSelectionHighlight(fp, this.decodedPads, this.decodedSilk));
        any = true;
      }
    }

    if (this.selectedUuid && !excludeUuids?.has(this.selectedUuid)) {
      if (this.selectedKind === "segment") {
        const seg = this.sessionSegments.get(this.selectedUuid);
        if (seg) {
          container.addChild(bakeSegmentHighlight(seg));
          any = true;
        }
      } else if (this.selectedKind === "via") {
        const via = this.sessionVias.get(this.selectedUuid);
        if (via) {
          container.addChild(bakeViaHighlight(via));
          any = true;
        }
      } else if (this.selectedKind === "graphic") {
        const g = this.sessionGraphics.get(this.selectedUuid);
        if (g) {
          container.addChild(bakeGraphicHighlight(g));
          any = true;
        }
      } else if (this.selectedKind === "text") {
        const t = this.sessionTexts.get(this.selectedUuid);
        if (t) {
          container.addChild(bakeTextHighlight(t));
          any = true;
        }
      }
      // selectedKind === "footprint" is already covered by the
      // selectedUuids loop above -- a footprint's own uuid is always kept
      // in sync with selectedUuids, so drawing it again here would double
      // the outline.
    }

    if (!any) return;
    this.selectionLayer = container;
    this.world.addChild(this.selectionLayer);
  }

  /**
   * Scales and centers the world container so the baked geometry fills
   * the canvas. Without this, 1 board mm = 1 px with no camera at all, so
   * a real board (tens to hundreds of mm) renders as a speck in the
   * corner of the canvas -- this was caught from an actual screenshot,
   * not assumed. Runs once per loaded board (see cameraInitialized); the
   * user's own pan/zoom (onWheel, empty-space drag below) takes over after
   * that. Public so the toolbar's "Zoom to Fit" button can call it back on
   * demand once the user has panned/zoomed away.
   */
  fitToView(): void {
    this.world.scale.set(1);
    this.world.position.set(0, 0);

    const screen = this.app.screen;
    if (screen.width <= 0 || screen.height <= 0) {
      // PixiJS's ResizePlugin (resizeTo) reads canvas.parentElement's
      // clientWidth/clientHeight synchronously, once, at app.init() time --
      // there is no ResizeObserver, no wait for layout. If that ran before
      // the parent's flex layout had settled, app.screen is still {0,0}
      // here. Scaling the world by 0 in that case would zoom the whole
      // board down to nothing -- and since cameraInitialized only ever
      // gates the FIRST auto-fit, an unedited board would never get
      // another chance: nothing else calls fitToView() again on its own.
      // Retrying on the next frame (bounded, so a canvas that genuinely
      // never gets a size -- a detached/hidden tab -- can't schedule this
      // forever) is cheap insurance against a real timing race, not
      // hypothetical: this is exactly the kind of "everything computed
      // correctly, nothing threw, the board is just invisible" bug that
      // produces zero console errors.
      if (!this.destroyed && this.fitToViewRetries < 30) {
        this.fitToViewRetries++;
        requestAnimationFrame(() => this.fitToView());
      }
      return;
    }

    const bounds = contentBounds(this.world);
    if (!bounds || bounds.width <= 0 || bounds.height <= 0) {
      // A genuinely empty board (New blank project, before anything is
      // placed) has no geometry at all, so there is nothing to fit to --
      // but leaving world.scale at PixiJS's default of 1 (as set above)
      // means 1 board millimetre = 1 screen pixel, with the origin pinned
      // to the canvas's own top-left corner. screenToWorld (onPointerDown)
      // uses this same transform to place whatever the user clicks first
      // (a footprint, a zone's first vertex): a click near screen-center on
      // a ~1000px canvas would land at world (500, 400) -- half a metre
      // from the origin, nowhere near a real board -- and every following
      // fitToView (each CREATE_FOOTPRINT/CREATE_ZONE reconnects for fresh
      // data, resetting cameraInitialized) would then zoom out to include
      // both the origin and that far-off point, rendering the real content
      // as a barely-visible speck. Caught from a real placed footprint
      // landing at (722.8, 256.8) -- exactly this canvas's own screen-pixel
      // click offset -- not assumed. A default ~100mm view centered on the
      // origin (roughly KiCad's own default sheet scale) gives the first
      // click a sane world position instead; a real board's own true extent
      // takes over via the very next fitToView once real content exists.
      const defaultViewMm = 100;
      const scale = (Math.min(screen.width, screen.height) * 0.9) / defaultViewMm;
      this.world.scale.set(scale);
      this.world.position.set(screen.width / 2, screen.height / 2);
      this.cameraInitialized = true;
      this.updateGrid();
      return;
    }
    this.cameraInitialized = true;

    const padding = 0.9;
    const scale = Math.min(
      (screen.width / bounds.width) * padding,
      (screen.height / bounds.height) * padding,
    );

    this.world.scale.set(scale);
    this.world.position.set(
      screen.width / 2 - (bounds.x + bounds.width / 2) * scale,
      screen.height / 2 - (bounds.y + bounds.height / 2) * scale,
    );
    this.updateGrid();
  }

  /** DrcPanel entry point: pans (never rezooms) so world point (x, y) is
   * centered on screen -- "jump to this violation" without the jarring
   * scale jump a full fitToView would cause. */
  centerOn(x: number, y: number): void {
    const screen = this.app.screen;
    this.world.position.set(screen.width / 2 - x * this.world.scale.x, screen.height / 2 - y * this.world.scale.y);
    this.updateGrid();
  }

  /** Review surface: selects every footprint in uuids that exists on this board (multi-select is footprint-only),
   * so "show me what this proposal changes" highlights them. Returns how many were selected. */
  selectFootprints(uuids: readonly string[]): number {
    if (!this.meta) return 0;
    const have = new Set(this.meta.footprints.map((f) => f.uuid));
    const hit = uuids.filter((u) => have.has(u));
    this.selectedUuids = new Map(hit.map((u) => [u, "footprint" as SelectedKind]));
    this.selectedUuid = hit.at(-1) ?? null;
    this.selectedKind = hit.length ? "footprint" : null;
    this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
    this.rebakeSelectionHighlight();
    return hit.length;
  }

  /** Assistant citation click: selects a footprint by id and pans to it. Returns false (and does nothing) for
   * an id that is not a footprint on this board -- traces/vias have no position lookup here. */
  focusFootprint(uuid: string): boolean {
    const fp = this.meta?.footprints.find((f) => f.uuid === uuid);
    if (!fp) return false;
    this.selectedUuids = new Map([[uuid, "footprint" as SelectedKind]]);
    this.selectedUuid = uuid;
    this.selectedKind = "footprint";
    this.events.emit("selectionChanged", [uuid]);
    this.rebakeSelectionHighlight();
    this.centerOn(fp.pos[0], fp.pos[1]);
    return true;
  }

  /** Resolves which kind of object a hit-test uuid refers to. Footprints
   * are the fallback: everything the hit grid can return is a session-
   * tracked segment/via/graphic/text or a footprint (buildHitGrid's own
   * entries only ever come from those five sources). */
  private kindOf(uuid: string): SelectedKind {
    if (this.sessionSegments.has(uuid)) return "segment";
    if (this.sessionVias.has(uuid)) return "via";
    if (this.sessionGraphics.has(uuid)) return "graphic";
    if (this.sessionTexts.has(uuid)) return "text";
    return "footprint";
  }

  /** Every footprint uuid (marquee/multi-select is footprint-only, see
   * selectedUuids' own doc comment) whose hit-test bbox intersects the
   * rectangle between a and b -- a plain linear scan over hitGridEntries
   * (built once per rebake, not per frame), same performance reasoning as
   * findSnapCandidate: this only runs once per marquee-drag release. */
  private resolveMarquee(a: Point, b: Point): string[] {
    const box: BBox = {
      minX: Math.min(a.x, b.x),
      maxX: Math.max(a.x, b.x),
      minY: Math.min(a.y, b.y),
      maxY: Math.max(a.y, b.y),
    };
    return this.hitGridEntries
      .filter((e) => this.kindOf(e.uuid) === "footprint" && intersects(e.bbox, box))
      .map((e) => e.uuid);
  }

  private onPointerDown(ev: FederatedPointerEvent): void {
    const local = this.world.toLocal(ev.global);

    // The object lifecycle protocol's tools take over the gesture entirely while active -- creating a
    // new object, not selecting/dragging an existing one.
    if (this.toolMode === "trace") {
      if (this.writeAccess) this.beginTraceDraw(local);
      return;
    }
    if (this.toolMode === "via") {
      if (this.writeAccess) {
        const { point, netId } = this.resolveSnap(local);
        this.viaPlacementPoint = { x: point.x, y: point.y, netId };
      }
      return;
    }
    if (this.toolMode === "zone") {
      if (this.writeAccess) this.handleZoneClick(local);
      return;
    }
    if (this.toolMode === "footprint") {
      if (this.writeAccess && this.footprintToPlace) this.footprintPlacementPoint = this.snapPoint(local);
      return;
    }
    if (this.toolMode === "graphic") {
      if (this.writeAccess) this.beginGraphicDraw(local);
      return;
    }
    if (this.toolMode === "text") {
      if (this.writeAccess) this.textPlacementPoint = this.snapPoint(local);
      return;
    }

    if (!this.hitGrid) return;
    const hit = this.hitGrid.hitTest(local.x, local.y);
    const hitKind = hit ? this.kindOf(hit.uuid) : null;
    const shift = ev.shiftKey;

    if (hit && hitKind === "footprint") {
      if (shift) {
        // Shift+click a footprint: toggle its membership in the
        // multi-selection. Never starts a drag on its own (a shift-click is
        // purely a selection-modifier gesture in this design) -- release
        // without moving is enough to change the selection.
        if (this.selectedUuids.has(hit.uuid)) {
          this.selectedUuids.delete(hit.uuid);
        } else {
          this.selectedUuids.set(hit.uuid, "footprint");
        }
        const last = [...this.selectedUuids.keys()].at(-1) ?? null;
        this.selectedUuid = last;
        this.selectedKind = last ? "footprint" : null;
        this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
        this.rebakeSelectionHighlight();
        return;
      }
      if (!this.selectedUuids.has(hit.uuid)) {
        // Clicked a footprint outside the current multi-selection: replace
        // it with just this one (matches single-select behavior when there
        // was no multi-selection to begin with).
        this.selectedUuids = new Map([[hit.uuid, "footprint"]]);
      }
      // else: clicked one of an already-multi-selected footprint -- keep
      // the whole selection intact so the drag below moves the group.
      this.selectedUuid = hit.uuid;
      this.selectedKind = "footprint";
      this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
    } else if (hit) {
      // A non-footprint hit (segment/via/graphic/text): single-select
      // only -- multi-select is footprint-only (selectedUuids' own doc
      // comment).
      this.selectedUuids.clear();
      this.selectedUuid = hit.uuid;
      this.selectedKind = hitKind;
      this.events.emit("selectionChanged", [hit.uuid]);
    } else if (!shift) {
      // Empty canvas, no shift: deselect (matches this engine's original
      // single-select behavior).
      this.selectedUuids.clear();
      this.selectedUuid = null;
      this.selectedKind = null;
      this.events.emit("selectionChanged", []);
    }
    // else: empty canvas WITH shift -- preserve whatever's already
    // selected; falls through to a possible marquee-add drag below.

    if (!hit || hitKind !== "footprint" || !this.writeAccess || !this.meta) {
      // Empty space, a non-footprint object (segments/vias have no MOVE
      // mutation to drag with), or a hit this session can't mutate: pan
      // instead of lifting a footprint (or, if shift is held and nothing
      // was hit, arm a marquee-select drag instead -- see marqueeStart's
      // own doc comment for why marquee is shift-gated rather than
      // replacing plain-drag's existing pan gesture outright). Read-only
      // sessions can still look around/select. Selection may still have
      // changed above, so draw/clear the highlight normally.
      this.rebakeSelectionHighlight();
      if (!hit && shift) {
        this.marqueeStart = { x: local.x, y: local.y };
        this.marqueeLayer = new Graphics();
        this.world.addChild(this.marqueeLayer);
        return;
      }
      this.pan = {
        startScreen: { x: ev.global.x, y: ev.global.y },
        startPos: { x: this.world.position.x, y: this.world.position.y },
      };
      return;
    }

    // Only the unlocked members of the (possibly multi-) selection actually
    // lift; a locked one is excluded from the drag entirely, same rule as
    // this engine's original single-object lock gate.
    const liftUuids = [...this.selectedUuids.keys()].filter((u) => {
      const f = this.meta!.footprints.find((x) => x.uuid === u);
      return f && !f.locked;
    });
    if (liftUuids.length === 0) {
      // Every selected member is locked (including a lone locked
      // footprint, preserving this engine's original single-object
      // behavior exactly).
      this.rebakeSelectionHighlight();
      this.events.emit("mutationRejected", { reason: "locked" });
      this.pan = {
        startScreen: { x: ev.global.x, y: ev.global.y },
        startPos: { x: this.world.position.x, y: this.world.position.y },
      };
      return;
    }

    const startPositions = new Map<string, { x: number; y: number }>();
    const hotContainer = new Container();
    const liftSet = new Set(liftUuids);
    for (const u of liftUuids) {
      const f = this.meta.footprints.find((x) => x.uuid === u)!;
      startPositions.set(u, { x: f.pos[0], y: f.pos[1] });
      // Re-bake just this footprint's own pads/silk at local origin (pos
      // zeroed, angle/flip kept) so the lifted copy is already correctly
      // rotated/mirrored; dragging only ever moves the container from here.
      // Placed at its own absolute start position as a child of the shared
      // hotContainer -- see hotGeometry's own doc comment for why moving
      // just the parent by the pointer's raw delta is enough to move every
      // lifted footprint together, without recomputing anything per child.
      const liftedFp: FootprintMeta = { ...f, pos: [0, 0, f.pos[2]] };
      // Pads (every bucket -- the hot preview shows a lifted footprint's
      // full copper regardless of the current layer toggles, matching this
      // engine's pre-existing drag behavior) and silk (both sides), bundled
      // into one moved child now that bakeFootprintGeometry no longer bakes
      // silk itself (see its own doc comment).
      const padsG = bakeFootprintGeometry([liftedFp], this.decodedPads, undefined, undefined, this.highlightedNetId);
      const silkFrontG = bakeFootprintSilk([liftedFp], this.decodedSilk, "F.SilkS");
      const silkBackG = bakeFootprintSilk([liftedFp], this.decodedSilk, "B.SilkS");
      padsG.position.set(f.pos[0], f.pos[1]);
      silkFrontG.position.set(f.pos[0], f.pos[1]);
      silkBackG.position.set(f.pos[0], f.pos[1]);
      hotContainer.addChild(padsG, silkFrontG, silkBackG);
    }
    this.drag = { uuids: liftUuids, startWorld: { x: local.x, y: local.y }, startPositions };
    this.rebakeGeometry(liftSet); // lift: remove these footprints' real pads...
    this.rebakeSilk(liftSet); // ...their silk...
    this.rebakeMarkers(liftSet); // ...their markers...
    this.rebakeCourtyard(liftSet); // ...and their courtyard outlines, from the baked layers
    // Highlight excluded during the drag itself (see rebakeCourtyard's doc
    // comment); moveSelectedMany's own rebake() at drop redraws it at the
    // new position.
    this.rebakeSelectionHighlight(liftSet);
    this.hotGeometry = hotContainer;
    this.world.addChild(this.hotGeometry);
  }

  /** pointermove during a footprint drag transforms only (no
   * geometry recomputation) -- it moves this.hotGeometry, nothing else.
   * During a pan, it's the camera (this.world.position) that moves. During
   * a trace draw, it redraws a rubber-band preview line -- an ephemeral
   * visual aid, never baked/sent, the creation-tool equivalent of a drag
   * lift's HotContainer, not "recomputing baked geometry" in the sense
   * the steady-state-only-transform rule forbids (that rule is about the STEADY-STATE layers, which this
   * never touches until CREATE_TRACE's ACK triggers a real rebake). */
  private onPointerMove(ev: FederatedPointerEvent): void {
    if (this.traceDraw && this.tracePreviewLayer) {
      const end = this.snapPoint(this.world.toLocal(ev.global));
      const hits = this.findLiveClearanceHits(this.traceDraw.start, end, this.traceDraw.netId);
      const color = hits.length > 0 ? KICAD_THEME.routingViolation : KICAD_THEME.copperFront;
      this.tracePreviewLayer.clear();
      this.tracePreviewLayer
        .moveTo(this.traceDraw.start.x, this.traceDraw.start.y)
        .lineTo(end.x, end.y)
        .stroke({ width: this.routingSettings.width, color, alpha: 0.6 });
      this.clearanceHighlightLayer?.clear();
      for (const hit of hits) {
        this.clearanceHighlightLayer
          ?.circle(hit.x, hit.y, hit.radius)
          .fill({ color: KICAD_THEME.routingViolation, alpha: 0.15 })
          .stroke({ width: 0.1, color: KICAD_THEME.routingViolation, alpha: 0.8 });
      }
      return;
    }
    if (this.graphicDraw && this.graphicPreviewLayer) {
      const end = this.snapPoint(this.world.toLocal(ev.global));
      this.graphicPreviewLayer.clear();
      this.graphicPreviewLayer
        .moveTo(this.graphicDraw.start.x, this.graphicDraw.start.y)
        .lineTo(end.x, end.y)
        .stroke({ width: this.graphicDrawSettings.width, color: KICAD_THEME.edgeCuts, alpha: 0.7 });
      return;
    }
    if (this.zoneDraw && this.zonePreviewLayer) {
      this.redrawZonePreview(this.snapPoint(this.world.toLocal(ev.global)));
      return;
    }
    if (this.drag && this.hotGeometry) {
      // Every lifted footprint's Graphics child already sits at its own
      // absolute start position within hotGeometry (see onPointerDown) --
      // moving just the shared parent container by the pointer's raw delta
      // since drag start is enough to move all of them together.
      const local = this.world.toLocal(ev.global);
      this.hotGeometry.position.set(local.x - this.drag.startWorld.x, local.y - this.drag.startWorld.y);
      return;
    }
    if (this.marqueeStart && this.marqueeLayer) {
      const local = this.world.toLocal(ev.global);
      this.marqueeLayer.clear();
      const x = Math.min(this.marqueeStart.x, local.x);
      const y = Math.min(this.marqueeStart.y, local.y);
      const w = Math.abs(local.x - this.marqueeStart.x);
      const h = Math.abs(local.y - this.marqueeStart.y);
      this.marqueeLayer
        .rect(x, y, w, h)
        .fill({ color: KICAD_THEME.selection, alpha: 0.12 })
        .stroke({ width: 0.1 / this.world.scale.x, color: KICAD_THEME.selection, alpha: 0.9 });
      return;
    }
    if (this.pan) {
      this.world.position.set(
        this.pan.startPos.x + (ev.global.x - this.pan.startScreen.x),
        this.pan.startPos.y + (ev.global.y - this.pan.startScreen.y),
      );
      this.updateGrid();
      return;
    }
    this.emitCursorMoved(this.world.toLocal(ev.global));
  }

  private emitCursorMoved(world: Point | null): void {
    const now = performance.now();
    if (now - this.lastCursorEmit < 100) return;
    this.lastCursorEmit = now;
    this.events.emit("cursorMoved", world ? { xMm: world.x, yMm: world.y } : null);
  }

  /** Zooms toward/away from the cursor, clamped to a sane scale range.
   * Standard "zoom to point" composition: capture the world point under
   * the cursor, rescale, then shift position so that same world point is
   * still under the cursor afterward. */
  private onWheel(ev: WheelEvent): void {
    ev.preventDefault();
    const rect = this.app.canvas.getBoundingClientRect();
    const screenPoint = { x: ev.clientX - rect.left, y: ev.clientY - rect.top };
    const worldPoint = this.world.toLocal(screenPoint);

    const factor = Math.exp(-ev.deltaY * 0.001);
    const newScale = Math.min(Math.max(this.world.scale.x * factor, 0.05), 200);
    this.world.scale.set(newScale);

    const screenAfter = this.world.toGlobal(worldPoint);
    this.world.position.set(
      this.world.position.x + (screenPoint.x - screenAfter.x),
      this.world.position.y + (screenPoint.y - screenAfter.y),
    );
    this.updateGrid();
  }

  /** Starts a trace draw: resolves (snaps, and inherits a net if it lands
   * on a real pad/track/via) and records the start point, and opens the
   * rubber-band preview layer onPointerMove will update. Called from
   * onPointerDown when the trace tool is active. */
  private beginTraceDraw(local: Point): void {
    const { point, netId } = this.resolveSnap(local);
    this.traceDraw = { start: point, netId };
    this.tracePreviewLayer = new Graphics();
    this.world.addChild(this.tracePreviewLayer);
    this.clearanceHighlightLayer = new Graphics();
    this.world.addChild(this.clearanceHighlightLayer);
    if (this.meta && this.defaultNetClass && this.defaultNetClass.clearance > 0) {
      this.clearanceIndex = new ClearanceIndex(this.meta.footprints, this.decodedPads, this.decodedTraces, this.decodedVias);
    }
  }

  /** Starts an outline (CREATE_GRAPHIC) draw -- same shape as
   * beginTraceDraw, scoped to Edge.Cuts. Layer isn't a GraphicDrawSettings
   * field because this first cut's board-outline tool is Edge.Cuts-only:
   * the server's "graphics" buffer only ever
   * populates from Edge.Cuts gr_line/gr_arc nodes (backend/internal/view/
   * buffers.go), so a gr_line drawn on any other layer would be created
   * successfully but silently never render for anyone, including a
   * reconnect of this same client -- an honesty problem worse than not
   * offering the choice. */
  private beginGraphicDraw(local: Point): void {
    this.graphicDraw = { start: this.snapPoint(local) };
    this.graphicPreviewLayer = new Graphics();
    this.world.addChild(this.graphicPreviewLayer);
  }

  /** Adds one vertex to the in-progress zone outline (or starts a new one),
   * closing and sending the polygon if this click landed near the first
   * vertex with at least 3 points already placed -- KiCad's own "click the
   * start point again to close" convention. Enter (onKeyDown) is the other
   * way to close, for a click that's hard to land exactly on the first
   * vertex at low zoom. */
  private handleZoneClick(local: Point): void {
    const snapped = this.snapPoint(local);
    if (!this.zoneDraw) {
      this.zoneDraw = { points: [snapped] };
      this.zonePreviewLayer = new Graphics();
      this.world.addChild(this.zonePreviewLayer);
      this.redrawZonePreview(snapped);
      return;
    }
    const first = this.zoneDraw.points[0];
    const closeThresholdWorld = 6 / this.world.scale.x; // ~6 screen px, at current zoom
    const dx = snapped.x - first.x;
    const dy = snapped.y - first.y;
    const nearFirst = Math.hypot(dx, dy) <= closeThresholdWorld;
    if (this.zoneDraw.points.length >= 3 && nearFirst) {
      this.finishZoneDraw();
      return;
    }
    this.zoneDraw.points.push(snapped);
    this.redrawZonePreview(snapped);
  }

  /** Redraws the zone-in-progress outline plus a closing rubber-band line
   * to cursor, and a small dot at each already-placed vertex so the user
   * can see where clicks landed. Purely visual, like tracePreviewLayer --
   * never baked/sent. */
  private redrawZonePreview(cursor: Point): void {
    if (!this.zoneDraw || !this.zonePreviewLayer) return;
    const pts = this.zoneDraw.points;
    const layer = this.zonePreviewLayer;
    layer.clear();
    layer.moveTo(pts[0].x, pts[0].y);
    for (let i = 1; i < pts.length; i++) layer.lineTo(pts[i].x, pts[i].y);
    layer.lineTo(cursor.x, cursor.y);
    layer.closePath();
    layer.stroke({ width: 0.1, color: KICAD_THEME.copperFront, alpha: 0.5 });
    for (const p of pts) layer.circle(p.x, p.y, 0.2).fill({ color: KICAD_THEME.copperFront, alpha: 0.9 });
  }

  /** Closes the in-progress zone outline and sends one CREATE_ZONE for the
   * whole polygon (matching "one mutation per gesture", extended here to "one
   * mutation per polygon"). Called from handleZoneClick (click near the
   * first vertex) or onKeyDown (Enter). Fewer than 3 points is simply
   * discarded -- not a valid polygon, and KiCad itself refuses to close one
   * this small too. */
  private finishZoneDraw(): void {
    const points = this.zoneDraw?.points ?? [];
    this.zoneDraw = null;
    if (this.zonePreviewLayer) {
      this.world.removeChild(this.zonePreviewLayer);
      this.zonePreviewLayer.destroy();
      this.zonePreviewLayer = null;
    }
    if (points.length < 3 || !this.protocol || !this.writeAccess) return;
    const s = this.zoneDrawSettings;
    this.protocol.send(
      "CREATE_ZONE",
      undefined,
      {
        layer: s.layer,
        net: s.net,
        net_name: s.netName,
        outline: points.map((p) => ({ x: p.x, y: p.y })),
        connect_pads_solid: s.connectPadsSolid,
        clearance: s.clearance,
        min_thickness: s.minThickness,
        thermal_gap: s.thermalGap,
        thermal_bridge_width: s.thermalBridgeWidth,
        min_island_area: 0,
        hatch_edge: 0.5,
        priority: 0,
      },
      this.docVersion,
    );
  }

  /** Snaps to the routing grid (matching the grid-snap convention, applied to
   * every object-lifecycle-protocol
   * creation tool, not just the original routing ones -- routingGridMm's
   * doc comment). */
  private snapPoint(p: Point): Point {
    return { x: snap(p.x, this.routingGridMm), y: snap(p.y, this.routingGridMm) };
  }

  /** Resolves where a trace/via placement point should actually land, and
   * what net (if any) it should inherit: snaps exactly onto the nearest
   * pad/existing-track-endpoint/via within snapRadiusMm and inherits its
   * net, falling back to plain grid-snap at net 0 (unconnected) when
   * nothing is close enough -- see findSnapCandidate. Consults live board
   * geometry (this.meta/decodedPads/decodedTraces/decodedVias), so it can
   * only resolve a real snap once a board is actually loaded. */
  private resolveSnap(local: Point): { point: Point; netId: number } {
    if (this.meta) {
      const candidate = findSnapCandidate(
        local.x,
        local.y,
        this.snapRadiusMm,
        this.meta.footprints,
        this.decodedPads,
        this.decodedTraces,
        this.decodedVias,
      );
      if (candidate) return { point: { x: candidate.x, y: candidate.y }, netId: candidate.netId };
    }
    return { point: this.snapPoint(local), netId: 0 };
  }

  /** The width/via-size the NEXT CREATE_TRACE/CREATE_VIA should use for a
   * placement that resolved netId via resolveSnap: the project's real
   * Default-net-class value once a real net was found and that data has
   * been pushed in (setDefaultNetClass), routingSettings' own manual
   * fallback otherwise -- either because nothing was found to snap onto
   * (netId 0) or because no net-class data is available yet. */
  private widthForNet(netId: number): number {
    if (netId !== 0 && this.defaultNetClass) return this.defaultNetClass.trackWidth;
    return this.routingSettings.width;
  }

  private viaSizeForNet(netId: number): { size: number; drill: number } {
    if (netId !== 0 && this.defaultNetClass) {
      return { size: this.defaultNetClass.viaDiameter, drill: this.defaultNetClass.viaDrill };
    }
    return { size: this.routingSettings.viaSize, drill: this.routingSettings.viaDrill };
  }

  /** onPointerMove's trace-tool branch: runs findClearanceViolations
   * against the in-progress candidate segment, or returns no hits at all
   * when there's no real clearance value to check against yet (this.meta
   * not loaded, or defaultNetClass/its clearance not resolved) -- never
   * substitutes a guessed clearance, per clearanceCheck.ts's own soundness
   * requirement. */
  private findLiveClearanceHits(start: Point, end: Point, netId: number): ClearanceHit[] {
    if (!this.clearanceIndex || !this.defaultNetClass || this.defaultNetClass.clearance <= 0) return [];
    return findClearanceViolations(
      {
        x1: start.x,
        y1: start.y,
        x2: end.x,
        y2: end.y,
        width: this.widthForNet(netId),
        netId,
        layerMask: segmentLayerMaskFor(this.routingSettings.layer),
      },
      this.defaultNetClass.clearance,
      this.clearanceIndex,
    );
  }

  /** pointerup ends the gesture: one MOVE_COMPONENT for the whole drag,
   * then the hot geometry is dropped -- moveSelected's own rebake
   * (via the optimistic apply) redraws the real layers at the new
   * position, so there is no separate "un-lift" step here. Trace/via tool
   * gestures are handled first and return early -- see moveSelected's own
   * "one mutation per gesture" doc comment, which this mirrors for
   * CREATE_TRACE/CREATE_VIA. Non-optimistic, unlike
   * moveSelected: rather than track a rollback for a brand-new object, the
   * client simply waits for ACK/PATCH (handled by applyPatchToLocalMeta) to
   * actually add it -- a create that never got confirmed just never
   * appears, which needs no rollback logic at all. */
  private onPointerUp(ev: FederatedPointerEvent): void {
    if (this.traceDraw) {
      const start = this.traceDraw.start;
      // The end point gets the same snap-and-inherit treatment as the
      // start (resolveSnap, not the plain grid-only snapPoint the rubber-
      // band preview still uses at pointermove rate -- see resolveSnap's
      // own doc comment for why this is a click-time-only cost). If both
      // ends resolve to a real, *different* net, this does not detect or
      // refuse the short: findLiveClearanceHits (onPointerMove) already
      // flags foreign-net copper the candidate gets too close to while
      // drawing, but nothing here hard-refuses the commit on that basis --
      // R-PCB-12's hard-refuse and R-PCB-13's escape hatch are still a
      // separate, not-yet-built piece of this phase. The start's net wins
      // arbitrarily when both are non-zero.
      const { point: end, netId: endNetId } = this.resolveSnap(this.world.toLocal(ev.global));
      const netId = this.traceDraw.netId !== 0 ? this.traceDraw.netId : endNetId;
      this.traceDraw = null;
      if (this.tracePreviewLayer) {
        this.world.removeChild(this.tracePreviewLayer);
        this.tracePreviewLayer.destroy();
        this.tracePreviewLayer = null;
      }
      if (this.clearanceHighlightLayer) {
        this.world.removeChild(this.clearanceHighlightLayer);
        this.clearanceHighlightLayer.destroy();
        this.clearanceHighlightLayer = null;
      }
      this.clearanceIndex = null;
      if ((start.x !== end.x || start.y !== end.y) && this.protocol && this.writeAccess) {
        this.protocol.send(
          "CREATE_TRACE",
          undefined,
          {
            start_x: start.x,
            start_y: start.y,
            end_x: end.x,
            end_y: end.y,
            width: this.widthForNet(netId),
            layer: this.routingSettings.layer,
            net: netId,
          },
          this.docVersion,
        );
      }
      return;
    }
    if (this.viaPlacementPoint) {
      const p = this.viaPlacementPoint;
      this.viaPlacementPoint = null;
      if (this.protocol && this.writeAccess) {
        const { size, drill } = this.viaSizeForNet(p.netId);
        this.protocol.send(
          "CREATE_VIA",
          undefined,
          {
            x: p.x,
            y: p.y,
            size,
            drill,
            layer1: "F.Cu",
            layer2: "B.Cu",
            net: p.netId,
          },
          this.docVersion,
        );
      }
      return;
    }
    if (this.graphicDraw) {
      const start = this.graphicDraw.start;
      const end = this.snapPoint(this.world.toLocal(ev.global));
      this.graphicDraw = null;
      if (this.graphicPreviewLayer) {
        this.world.removeChild(this.graphicPreviewLayer);
        this.graphicPreviewLayer.destroy();
        this.graphicPreviewLayer = null;
      }
      if ((start.x !== end.x || start.y !== end.y) && this.protocol && this.writeAccess) {
        this.protocol.send(
          "CREATE_GRAPHIC",
          undefined,
          { start_x: start.x, start_y: start.y, end_x: end.x, end_y: end.y, width: this.graphicDrawSettings.width, layer: "Edge.Cuts" },
          this.docVersion,
        );
      }
      return;
    }
    if (this.textPlacementPoint) {
      const p = this.textPlacementPoint;
      this.textPlacementPoint = null;
      if (this.protocol && this.writeAccess) {
        const s = this.textPlaceSettings;
        this.protocol.send(
          "CREATE_TEXT",
          undefined,
          { text: s.text, x: p.x, y: p.y, layer: s.layer, height: s.height, thickness: s.thickness },
          this.docVersion,
        );
      }
      return;
    }
    if (this.footprintPlacementPoint) {
      const p = this.footprintPlacementPoint;
      this.footprintPlacementPoint = null;
      if (this.protocol && this.writeAccess && this.footprintToPlace) {
        this.protocol.send(
          "CREATE_FOOTPRINT",
          undefined,
          { footprint_id: this.footprintToPlace, x: p.x, y: p.y, layer: "F.Cu" },
          this.docVersion,
        );
      }
      return;
    }
    if (this.marqueeStart) {
      const start = this.marqueeStart;
      this.marqueeStart = null;
      if (this.marqueeLayer) {
        this.world.removeChild(this.marqueeLayer);
        this.marqueeLayer.destroy();
        this.marqueeLayer = null;
      }
      const end = this.world.toLocal(ev.global);
      const hits = this.resolveMarquee(start, end);
      for (const uuid of hits) this.selectedUuids.set(uuid, "footprint");
      const last = hits.at(-1);
      if (last) {
        this.selectedUuid = last;
        this.selectedKind = "footprint";
      }
      this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
      this.rebakeSelectionHighlight();
      return;
    }
    if (this.pan) {
      this.pan = null;
      return;
    }
    if (!this.drag) return;
    const local = this.world.toLocal(ev.global);
    const dx = local.x - this.drag.startWorld.x;
    const dy = local.y - this.drag.startWorld.y;
    const uuids = this.drag.uuids;

    this.drag = null;
    if (this.hotGeometry) {
      this.world.removeChild(this.hotGeometry);
      this.hotGeometry = null;
    }

    if (dx === 0 && dy === 0) {
      // Pure click, nothing to send: undo the lift on every layer.
      this.rebakeGeometry();
      this.rebakeSilk();
      this.rebakeMarkers();
      this.rebakeCourtyard();
      this.rebakeSelectionHighlight();
      return;
    }
    this.moveSelectedMany(dx, dy, uuids);
  }

  /** Single-object convenience wrapper over moveSelectedMany -- kept for
   * API stability (its signature/default is unchanged), delegates entirely
   * to the generalized multi-object path. */
  moveSelected(dx: number, dy: number, targetUuid = this.selectedUuid, snapEnabled = true): void {
    if (!targetUuid) return;
    this.moveSelectedMany(dx, dy, [targetUuid], snapEnabled);
  }

  /**
   * Sends one MOVE_COMPONENT per footprint in targetUuids -- the real drag/
   * align entry point (one shared (dx, dy), applied independently to each
   * footprint's own authoritative position). snapEnabled matches the
   * modifier-key contract. A locked footprint, or one that already has a
   * move/rotate/flip in flight (isPendingFor), is silently skipped rather
   * than aborting the whole batch -- the rest of the selection still moves.
   *
   * Applies the snapped result to the local view immediately (optimistic;
   * the protocol's NACK handling -- "client rolls back to pre-drag transform" -- only
   * makes sense if something was applied before the round-trip completed)
   * rather than waiting for ACK/PATCH, since a full rebake only happens on
   * PATCH (another session's mutation) -- ACK alone never re-bakes, so
   * without this the moved footprint(s) would visually snap back to their
   * old position the instant the drag ends. handleControlFrame rolls each
   * one back independently on its own NACK (rollbackIfPending).
   *
   * doc_version bookkeeping: the server rejects any message whose
   * doc_version doesn't exactly match its own current one
   * (ws/router.go's NackStaleVersion check), and a successful
   * MOVE_COMPONENT bumps it by exactly 1. This engine's own this.docVersion
   * only updates once each ACK actually returns (async) -- sending every
   * message in this loop with today's this.docVersion would stamp all but
   * the first with an already-stale value the instant the first ACK lands,
   * NACKing the rest and forcing a RESYNC (confirmed in a real multi-drag
   * browser check). Tracked locally here instead, incremented once per
   * send, assuming each prior send in THIS batch succeeds -- true for the
   * WS connection's own single-read-pump, in-order processing, and the
   * only thing that could invalidate it (a genuinely concurrent edit from
   * another session racing in mid-batch) is already handled by the normal
   * NACK/rollback path for whichever entry that hits.
   */
  moveSelectedMany(dx: number, dy: number, targetUuids: readonly string[], snapEnabled = true): void {
    if (!this.meta || !this.protocol || !this.writeAccess) return;
    let movedAny = false;
    let optimisticDocVersion = this.docVersion;
    for (const targetUuid of targetUuids) {
      const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
      if (!fp) continue;
      const { x, y } = this.dragSession.computePosition(
        { x: fp.pos[0], y: fp.pos[1] },
        { x: dx, y: dy },
        snapEnabled,
      );
      if (this.sendMoveTo(targetUuid, x, y, optimisticDocVersion)) {
        optimisticDocVersion++;
        movedAny = true;
      }
    }
    if (movedAny) this.rebake();
  }

  /** Sends one MOVE_COMPONENT for targetUuid to the given ABSOLUTE (x, y),
   * applying it optimistically first -- the per-object body both
   * moveSelectedMany (a shared delta applied to every lifted footprint)
   * and alignSelected (align.ts's own, different computed target per
   * footprint) send through, so the "skip if locked/already pending,
   * apply, send, track rollback" logic exists exactly once. Returns
   * whether it actually sent (false if the footprint is missing, locked,
   * or already has a move/rotate/flip in flight) -- callers use this to
   * decide whether to advance their own optimisticDocVersion counter (see
   * moveSelectedMany's own doc comment for why that counter exists at
   * all) and whether anything needs a rebake(). */
  private sendMoveTo(targetUuid: string, x: number, y: number, optimisticDocVersion: number): boolean {
    if (!this.meta || !this.protocol) return false;
    const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
    if (!fp || fp.locked || this.isPendingFor(targetUuid)) return false;
    const prevPos = [...fp.pos] as [number, number, number];
    fp.pos = [x, y, fp.pos[2]];
    const seq = this.protocol.send("MOVE_COMPONENT", targetUuid, { x, y }, optimisticDocVersion);
    this.pendingRollbacks.set(seq, { uuid: targetUuid, pos: prevPos, layer: fp.layer, flipped: fp.flipped });
    return true;
  }

  /** Align/distribute tool entry point (align.ts): computes each selected
   * footprint's new absolute position for `mode` and sends one
   * MOVE_COMPONENT per one that actually moves, via the same sendMoveTo
   * body moveSelectedMany uses (same optimistic-apply/rollback/
   * doc_version-tracking discipline -- see moveSelectedMany's own doc
   * comment). Operates on the footprint subset of the current
   * multi-selection (selectedUuids is already footprint-only, see its own
   * doc comment); a locked member is excluded by sendMoveTo the same way
   * a drag excludes one. No-ops below the minimum item count each mode
   * needs (computeAlignedPositions' own doc comment). */
  alignSelected(mode: AlignMode): void {
    if (!this.meta || !this.protocol || !this.writeAccess) return;
    const candidates = [...this.selectedUuids.keys()]
      .map((uuid) => this.meta!.footprints.find((f) => f.uuid === uuid))
      .filter((fp): fp is FootprintMeta => !!fp && !fp.locked);
    if (candidates.length < 2) return;
    const items: AlignItem[] = candidates.map((fp) => ({
      uuid: fp.uuid,
      x: fp.pos[0],
      y: fp.pos[1],
      bbox: computeFootprintBBox(fp, this.decodedPads, this.decodedSilk),
    }));
    const results = computeAlignedPositions(items, mode);
    if (results.length === 0) return;
    let optimisticDocVersion = this.docVersion;
    let movedAny = false;
    for (const r of results) {
      if (this.sendMoveTo(r.uuid, r.x, r.y, optimisticDocVersion)) {
        optimisticDocVersion++;
        movedAny = true;
      }
    }
    if (movedAny) this.rebake();
  }

  /** Same optimistic-apply/rollback shape as moveSelectedMany -- see its doc
   * comment. Rotate has no multi-object form (only ever the primary
   * selectedUuid), unlike move. */
  rotateSelected(deltaAngle: number, snapEnabled = true): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    if (fp.locked) {
      this.events.emit("mutationRejected", { reason: "locked" });
      return;
    }
    if (this.isPendingFor(this.selectedUuid)) return; // see moveSelectedMany's doc comment
    const prevPos = [...fp.pos] as [number, number, number];
    const angle = this.dragSession.computeAngle(fp.pos[2], deltaAngle, snapEnabled);
    turnFootprintTo(fp, this.decodedPads, angle);
    this.rebake();
    const seq = this.protocol.send("ROTATE_COMPONENT", this.selectedUuid, { angle }, this.docVersion);
    this.pendingRollbacks.set(seq, {
      uuid: this.selectedUuid,
      pos: prevPos,
      layer: fp.layer,
      flipped: fp.flipped,
    });
  }

  /** Same optimistic-apply/rollback shape as moveSelectedMany/rotateSelected
   * -- see moveSelectedMany's doc comment. FLIP_COMPONENT carries no
   * parameters: the server already knows the target's current state, so
   * nothing needs sending beyond the target_uuid. No multi-object form,
   * same reasoning as rotateSelected. */
  flipSelected(): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    if (fp.locked) {
      this.events.emit("mutationRejected", { reason: "locked" });
      return;
    }
    if (this.isPendingFor(this.selectedUuid)) return; // see moveSelectedMany's doc comment
    const prevPos = [...fp.pos] as [number, number, number];
    const prevLayer = fp.layer;
    const prevFlipped = fp.flipped;
    this.applyFlipTransform(fp);
    this.rebake();
    const seq = this.protocol.send("FLIP_COMPONENT", this.selectedUuid, {}, this.docVersion);
    this.pendingRollbacks.set(seq, {
      uuid: this.selectedUuid,
      pos: prevPos,
      layer: prevLayer,
      flipped: prevFlipped,
    });
  }

  undo(): void {
    if (!this.protocol || !this.writeAccess) return;
    this.protocol.send("UNDO", undefined, {}, this.docVersion);
  }

  redo(): void {
    if (!this.protocol || !this.writeAccess) return;
    this.protocol.send("REDO", undefined, {}, this.docVersion);
  }

  // --- Object lifecycle protocol: public API for RoutingPanel/InspectorPanel ---

  get currentToolMode(): ToolMode {
    return this.toolMode;
  }

  /** RoutingPanel entry point: switches which gesture pointerdown/move/up
   * interpret. Cancels any in-progress draw so switching tools mid-gesture
   * can't leave a dangling preview layer or a half-sent mutation. */
  setToolMode(mode: ToolMode): void {
    if (this.toolMode === mode) return;
    this.cancelActiveTool();
    this.toolMode = mode;
    this.events.emit("toolModeChanged", mode);
  }

  /** Cancels whatever the active creation tool has in progress, without
   * changing toolMode itself -- used by setToolMode (switching tools) and
   * the Escape key (staying in the tool but discarding the current draw). */
  private cancelActiveTool(): void {
    this.traceDraw = null;
    if (this.tracePreviewLayer) {
      this.world.removeChild(this.tracePreviewLayer);
      this.tracePreviewLayer.destroy();
      this.tracePreviewLayer = null;
    }
    if (this.clearanceHighlightLayer) {
      this.world.removeChild(this.clearanceHighlightLayer);
      this.clearanceHighlightLayer.destroy();
      this.clearanceHighlightLayer = null;
    }
    this.clearanceIndex = null;
    this.viaPlacementPoint = null;
    this.graphicDraw = null;
    if (this.graphicPreviewLayer) {
      this.world.removeChild(this.graphicPreviewLayer);
      this.graphicPreviewLayer.destroy();
      this.graphicPreviewLayer = null;
    }
    this.zoneDraw = null;
    if (this.zonePreviewLayer) {
      this.world.removeChild(this.zonePreviewLayer);
      this.zonePreviewLayer.destroy();
      this.zonePreviewLayer = null;
    }
    this.footprintPlacementPoint = null;
    this.textPlacementPoint = null;
  }

  /** RoutingPanel entry point: updates the width/layer/via-size/via-drill
   * used by the NEXT CREATE_TRACE/CREATE_VIA this engine sends. Partial so
   * the panel can update one field at a time. */
  setRoutingSettings(partial: Partial<RoutingSettings>): void {
    this.routingSettings = { ...this.routingSettings, ...partial };
  }

  getRoutingSettings(): RoutingSettings {
    return this.routingSettings;
  }

  /** RoutingPanel entry point: pushes the project's real "Default" net
   * class track-width/via-size in, so the next trace/via that resolves a
   * real net via snapping uses it instead of routingSettings' hardcoded
   * fallback. null clears it (e.g. the project has no .kicad_pro net-class
   * data, or RoutingPanel's fetch failed) -- src/engine/ never fetches
   * this itself, matching setRoutingSettings' own "UI fetches, engine just
   * holds the resolved value" split. */
  setDefaultNetClass(values: DefaultNetClassValues | null): void {
    this.defaultNetClass = values;
  }

  /** ZonePanel entry point: updates the settings the NEXT CREATE_ZONE
   * (finishZoneDraw) will use. */
  setZoneDrawSettings(partial: Partial<ZoneDrawSettings>): void {
    this.zoneDrawSettings = { ...this.zoneDrawSettings, ...partial };
  }

  getZoneDrawSettings(): ZoneDrawSettings {
    return this.zoneDrawSettings;
  }

  /** GraphicTextPanel entry point: updates the outline-line width the NEXT
   * CREATE_GRAPHIC will use. */
  setGraphicDrawSettings(partial: Partial<GraphicDrawSettings>): void {
    this.graphicDrawSettings = { ...this.graphicDrawSettings, ...partial };
  }

  getGraphicDrawSettings(): GraphicDrawSettings {
    return this.graphicDrawSettings;
  }

  /** GraphicTextPanel entry point: updates the text/layer/height/thickness
   * the NEXT CREATE_TEXT will use. */
  setTextPlaceSettings(partial: Partial<TextPlaceSettings>): void {
    this.textPlaceSettings = { ...this.textPlaceSettings, ...partial };
  }

  getTextPlaceSettings(): TextPlaceSettings {
    return this.textPlaceSettings;
  }

  /** FootprintPanel entry point: arms (or disarms, via null) the footprint
   * library ID the next canvas click while toolMode is "footprint" will
   * place. Doesn't itself change toolMode -- FootprintPanel calls
   * setToolMode("footprint") separately, matching every other tool's own
   * "the panel drives both together" convention. */
  setFootprintToPlace(footprintId: string | null): void {
    this.footprintToPlace = footprintId;
  }

  getFootprintToPlace(): string | null {
    return this.footprintToPlace;
  }

  /** InspectorPanel entry point: the currently selected object's live data,
   * whichever kind it is. Returns null if nothing is selected, or if a
   * previously-selected segment/via/graphic/text has since been deleted
   * (or lost, e.g. by a RESYNC -- see SessionSegment's doc comment) out
   * from under the selection. */
  getSelectedObject():
    | { kind: "footprint"; uuid: string; footprint: FootprintMeta }
    | { kind: "segment"; uuid: string; segment: SessionSegment }
    | { kind: "via"; uuid: string; via: SessionVia }
    | { kind: "graphic"; uuid: string; graphic: GraphicsSegment }
    | { kind: "text"; uuid: string; text: TextItem }
    | null {
    if (!this.selectedUuid || !this.selectedKind) return null;
    if (this.selectedKind === "segment") {
      const segment = this.sessionSegments.get(this.selectedUuid);
      return segment ? { kind: "segment", uuid: this.selectedUuid, segment } : null;
    }
    if (this.selectedKind === "via") {
      const via = this.sessionVias.get(this.selectedUuid);
      return via ? { kind: "via", uuid: this.selectedUuid, via } : null;
    }
    if (this.selectedKind === "graphic") {
      const graphic = this.sessionGraphics.get(this.selectedUuid);
      return graphic ? { kind: "graphic", uuid: this.selectedUuid, graphic } : null;
    }
    if (this.selectedKind === "text") {
      const text = this.sessionTexts.get(this.selectedUuid);
      return text ? { kind: "text", uuid: this.selectedUuid, text } : null;
    }
    const footprint = this.meta?.footprints.find((f) => f.uuid === this.selectedUuid);
    return footprint ? { kind: "footprint", uuid: this.selectedUuid, footprint } : null;
  }

  /** InspectorPanel entry point: sends EDIT_OBJECT for the current
   * selection (a segment/graphic's width, a via's size/drill, or a text's
   * text/height/thickness -- backend/internal/session/
   * edit.go's own dispatch on node kind). Non-optimistic like the rest of
   * The object lifecycle protocol's create/delete handling here: the input simply reflects the
   * server's resolved value once ACK/PATCH arrives via
   * applyPatchToLocalMeta, rather than tracking a rollback. */
  editSelectedObject(params: EditObjectParams): void {
    if (!this.selectedUuid || !this.protocol || !this.writeAccess) return;
    if (
      this.selectedKind !== "segment" &&
      this.selectedKind !== "via" &&
      this.selectedKind !== "graphic" &&
      this.selectedKind !== "text"
    ) {
      return;
    }
    this.protocol.send("EDIT_OBJECT", this.selectedUuid, params, this.docVersion);
  }

  /** InspectorPanel / batch-lock entry point: sends SET_LOCKED for a single
   * footprint uuid. Non-optimistic (same reasoning as editSelectedObject):
   * locking isn't a drag-shaped gesture needing instant visual feedback, so
   * there's no real cost to waiting for the real ACK/PATCH (applyPatchToLocalMeta's
   * own "SET_LOCKED" case) before the checkbox/marker actually flips,
   * unlike moveSelectedMany's optimistic-apply-then-rollback shape. */
  setLocked(uuid: string, locked: boolean): void {
    if (!this.protocol || !this.writeAccess) return;
    this.protocol.send("SET_LOCKED", uuid, { locked } satisfies SetLockedParams, this.docVersion);
  }

  /** Batch-lock entry point: sends one SET_LOCKED per uuid in the current
   * multi-selection (or the single selectedUuid if nothing is
   * multi-selected), same doc_version-tracking discipline as
   * moveSelectedMany/deleteSelected (see moveSelectedMany's own doc
   * comment for why a synchronous burst can't all share today's
   * this.docVersion). */
  setLockedForSelection(locked: boolean): void {
    if (!this.protocol || !this.writeAccess) return;
    const uuids = this.selectedUuids.size > 0 ? [...this.selectedUuids.keys()] : this.selectedUuid ? [this.selectedUuid] : [];
    let optimisticDocVersion = this.docVersion;
    for (const uuid of uuids) {
      this.protocol.send("SET_LOCKED", uuid, { locked } satisfies SetLockedParams, optimisticDocVersion);
      optimisticDocVersion++;
    }
  }

  /** Ctrl/Cmd+C: copies the current selection's uuids into the clipboard
   * (clipboard's own doc comment covers why this holds uuids, not a
   * geometry snapshot). */
  copySelection(): void {
    const uuids = this.selectedUuids.size > 0 ? [...this.selectedUuids.keys()] : this.selectedUuid ? [this.selectedUuid] : [];
    this.clipboard = new Set(uuids);
  }

  /** Ctrl/Cmd+V: duplicates every uuid currently in the clipboard. */
  pasteClipboard(): void {
    this.duplicateUuids([...this.clipboard]);
  }

  /** Ctrl/Cmd+D: copies and pastes the current selection in one step,
   * without touching the persistent clipboard (so a later plain Ctrl+V
   * still pastes whatever was last explicitly copied). */
  duplicateSelection(): void {
    const uuids = this.selectedUuids.size > 0 ? [...this.selectedUuids.keys()] : this.selectedUuid ? [this.selectedUuid] : [];
    this.duplicateUuids(uuids);
  }

  /** Sends one DUPLICATE_OBJECT per uuid, offset by a small fixed amount
   * (KiCad's own paste-offset convention is a reasonable reference) --
   * same doc_version-tracking discipline as moveSelectedMany/deleteSelected
   * (see moveSelectedMany's own doc comment). Clears the current selection
   * immediately (a paste/duplicate always replaces it, the same way a
   * plain click replacing the selection does): handleControlFrame's ACK
   * case adds each resulting new uuid back in as its own ACK arrives, so
   * once every ACK has returned the selection is exactly the newly
   * created copies, ready to drag away from the originals. */
  private duplicateUuids(uuids: readonly string[]): void {
    if (!this.protocol || !this.writeAccess || uuids.length === 0) return;
    const pasteOffsetMm = 2;
    this.selectedUuids.clear();
    this.selectedUuid = null;
    this.selectedKind = null;
    this.events.emit("selectionChanged", []);
    let optimisticDocVersion = this.docVersion;
    for (const uuid of uuids) {
      const seq = this.protocol.send(
        "DUPLICATE_OBJECT",
        undefined,
        { source_uuid: uuid, dx: pasteOffsetMm, dy: pasteOffsetMm } satisfies DuplicateObjectParams,
        optimisticDocVersion,
      );
      optimisticDocVersion++;
      this.pendingDuplicateSeqs.add(seq);
    }
  }

  /** Delete tool / Delete-key entry point: sends one DELETE_OBJECT per
   * uuid in the current multi-selection, or the single non-footprint
   * selectedUuid when selectedUuids is empty (a segment/via/graphic/text,
   * which never populates selectedUuids -- see its own doc comment).
   * Generic over object kind (backend/internal/session/structural.go's
   * DeleteObject already supports "any of footprint, segment, or via") --
   * non-optimistic, same reasoning as editSelectedObject. Tracks doc_version
   * locally across the batch the same way moveSelectedMany does (see its
   * own doc comment) -- confirmed by a real multi-delete browser check that
   * stamping every send with today's this.docVersion NACKs everything past
   * the first the instant it succeeds, forcing a RESYNC. */
  deleteSelected(): void {
    if (!this.protocol || !this.writeAccess) return;
    const uuids = this.selectedUuids.size > 0 ? [...this.selectedUuids.keys()] : this.selectedUuid ? [this.selectedUuid] : [];
    let optimisticDocVersion = this.docVersion;
    for (const uuid of uuids) {
      this.protocol.send("DELETE_OBJECT", uuid, {}, optimisticDocVersion);
      optimisticDocVersion++;
    }
  }

  get hasWriteAccess(): boolean {
    return this.writeAccess;
  }

  /** Read access to the current board metadata for sidebar panels (nets
   * list, layers list) -- not per-frame data, so a plain getter fits
   * CLAUDE.md's boundary rule (React calls imperative engine methods; it's
   * the render-loop's per-frame values, like cursor position, that must
   * never cross into React state). Panels refresh on docVersionChanged/
   * selectionChanged, the same coarse events the sidebar already uses. */
  get boardMeta(): BoardLoadMeta | null {
    return this.meta;
  }

  /** Looks up one footprint's current metadata by UUID, for the sidebar's
   * selection inspector panel. */
  getFootprintMeta(uuid: string): FootprintMeta | undefined {
    return this.meta?.footprints.find((f) => f.uuid === uuid);
  }

  // Idempotent: safe under React StrictMode's mount -> unmount -> mount.
  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    // Invalidates any in-flight bakeZoneFillsChunked run so it degrades to
    // a cheap no-op scan instead of building Meshes for a destroyed world.
    this.zoneBakeGeneration++;
    this.canvas.removeEventListener("wheel", this.wheelHandler);
    window.removeEventListener("keydown", this.keydownHandler);
    this.canvas.removeEventListener("webglcontextlost", this.contextLostHandler);
    this.canvas.removeEventListener("webglcontextrestored", this.contextRestoredHandler);
    this.protocol?.disconnect();
    // this.app.init() (constructor) is async and un-awaited; destroying the
    // Application before it resolves throws inside PixiJS, because init()
    // is what installs its internal plugins (resize, ticker, ...) --
    // concretely "this._cancelResize is not a function" when destroy()
    // tries to tear down a resize plugin that was never installed. This is
    // not a hypothetical: React 18 StrictMode's dev-mode mount -> unmount ->
    // mount cycle runs synchronously, well before init()'s promise settles,
    // so the very first destroy() call always hit this. ready always
    // resolves (never rejects -- see the constructor's own .catch()), so
    // just wait for it before tearing down, the same way connect() already
    // does.
    //
    // app.destroy() with NO argument (removeView defaults to false) is
    // deliberate, not an oversight: `removeView: true` makes PixiJS itself
    // rip the <canvas> element out of its parent DOM node. PCBEditor.tsx's
    // JSX owns that canvas -- React created it, React's own unmount is what
    // should eventually remove it, never this engine reaching into the DOM
    // React thinks it's managing. Under StrictMode's dev-mode mount ->
    // unmount -> mount cycle React reuses the *same* canvas DOM node across
    // the synthetic unmount (it doesn't get recreated), so a `true` here
    // would permanently detach the one-and-only canvas from the document
    // the instant the first (StrictMode-simulated) instance's destroy()
    // ran -- the second, surviving PCBViewerEngine then renders correctly
    // into a canvas that is simply no longer part of the visible page.
    // Every symptom of that matches exactly: 100% reproducible in dev mode,
    // zero console errors (nothing throws -- the canvas just isn't there),
    // and it was found by tracing a real "blank canvas, no errors" report
    // to `canvasExists: false` in a live page, not guessed.
    // Registered in canvasLifecycle (see its own doc comment) so a new
    // engine constructed on this exact canvas -- StrictMode's dev-mode
    // remount is the real-world case -- waits for app.destroy() to
    // actually finish before calling app.init() itself, instead of racing
    // it for the same canvas's WebGL context.
    const teardown = this.ready.then((ok) => {
      if (ok) this.app.destroy();
    });
    canvasLifecycle.set(this.canvas, teardown);
  }

  /**
   * event.preventDefault() is what tells the browser this page wants a
   * chance at restoration instead of a permanent loss -- PixiJS's own
   * ContextSystem listener already does this too (attached during
   * app.init(), so it runs before this one), making this call redundant
   * but harmless. The actual fix is pausing the ticker: without it,
   * PixiJS keeps issuing draw calls every frame against a context that no
   * longer exists, each one failing shader compilation -- that's the wall
   * of "Could not retrieve shader source"/"Attribute ... not present"
   * console spam, and why the canvas goes blank instead of erroring once.
   */
  private onContextLost(ev: Event): void {
    ev.preventDefault();
    console.warn("PCBViewerEngine: WebGL context lost -- pausing render until restored");
    this.app.ticker.stop();
  }

  /**
   * Only fires if the browser actually restores the context (not
   * guaranteed, and on no fixed timeline). PixiJS's contextChange runner
   * -- triggered by its own handler on this same event -- re-uploads
   * shaders/textures/buffers, so resuming the ticker is the only thing
   * left to do here: nothing about the document/session state was lost,
   * only GPU resources.
   */
  private onContextRestored(): void {
    console.info("PCBViewerEngine: WebGL context restored -- resuming render");
    this.app.ticker.start();
  }

  /**
   * Keyboard shortcuts for the selected footprint: R rotates CCW (Shift+R
   * CW, matching KiCad's own default rotate direction and the sidebar's
   * Rotate CCW/CW buttons), F flips. Ignored while a modifier key that
   * maps to a browser/OS shortcut is held (Ctrl/Cmd/Alt -- e.g. Ctrl+F is
   * "find in page", not "flip") and while focus is on a form control, so
   * a global window listener can't hijack normal typing or browser
   * chrome. rotateSelected/flipSelected are themselves no-ops without a
   * selection or write access, so no need to duplicate that guard here.
   */
  private onKeyDown(ev: KeyboardEvent): void {
    const target = ev.target as HTMLElement | null;
    if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return;

    // A small, explicit set of exceptions to the blanket "don't hijack
    // browser shortcuts" rule below -- checked first so e.g. Ctrl+A selects
    // every footprint instead of falling through to the guard and doing
    // nothing.
    if (ev.ctrlKey || ev.metaKey) {
      switch (ev.key.toLowerCase()) {
        case "a":
          this.selectAllFootprints();
          ev.preventDefault();
          return;
        case "c":
          this.copySelection();
          ev.preventDefault();
          return;
        case "v":
          this.pasteClipboard();
          ev.preventDefault();
          return;
        case "d":
          this.duplicateSelection();
          ev.preventDefault();
          return;
      }
    }
    if (ev.ctrlKey || ev.metaKey || ev.altKey) return;

    switch (ev.key.toLowerCase()) {
      case "r":
        this.rotateSelected(ev.shiftKey ? -90 : 90);
        ev.preventDefault();
        break;
      case "f":
        this.flipSelected();
        ev.preventDefault();
        break;
      case "delete":
      case "backspace":
        // Generic across object kinds (deleteSelected's own doc comment);
        // a no-op if nothing is selected or the session is read-only.
        this.deleteSelected();
        ev.preventDefault();
        break;
      case "escape":
        // Discards an in-progress trace/via/zone/graphic/text draw without
        // leaving the tool (KiCad's own Escape behavior for an active
        // drawing command), then returns to the select tool, and clears
        // the current selection.
        this.setToolMode("select");
        this.selectedUuids.clear();
        this.selectedUuid = null;
        this.selectedKind = null;
        this.events.emit("selectionChanged", []);
        this.rebakeSelectionHighlight();
        ev.preventDefault();
        break;
      case "enter":
        // Closes the in-progress zone polygon (handleZoneClick's own doc
        // comment on why this exists alongside "click near the first
        // vertex") -- a no-op for every other tool.
        if (this.zoneDraw) {
          this.finishZoneDraw();
          ev.preventDefault();
        }
        break;
    }
  }

  /** Ctrl/Cmd+A: selects every footprint on the board. Multi-select is
   * footprint-only (selectedUuids' own doc comment), so segments/vias/
   * graphics/text are never included here. */
  private selectAllFootprints(): void {
    if (!this.meta) return;
    this.selectedUuids = new Map(this.meta.footprints.map((fp) => [fp.uuid, "footprint" as SelectedKind]));
    const last = this.meta.footprints.at(-1);
    this.selectedUuid = last?.uuid ?? null;
    this.selectedKind = last ? "footprint" : null;
    this.events.emit("selectionChanged", [...this.selectedUuids.keys()]);
    this.rebakeSelectionHighlight();
  }
}

/** Builds the hit-test grid from each footprint's CURRENT world-space bbox,
 * recomputed from its real pad/silk geometry (computeFootprintBBox) rather
 * than the stale FootprintMeta.bbox field, which is never updated after a
 * move/rotate/flip -- see that function's doc comment for why this matters.
 * Extended for the object lifecycle protocol: every
 * session-created segment/via (see SessionSegment's doc comment for why
 * only THOSE, not every segment/via on the board, can be included here) is
 * added as its own hit-test entry, reusing hittest.ts's existing generic
 * SpatialGrid rather than a second, parallel hit-test mechanism -- it
 * already buckets/resolves ties on nothing more than uuid/bbox/layerOrder,
 * so a segment or via entry is exactly as valid an entry as a footprint's.
 * layerOrder places segments above footprints and vias above segments on a
 * tie (SpatialGrid.hitTest already prefers the smallest bbox first, so this
 * mostly matters for exact overlaps), consistent with a via/trace usually
 * being the more precise, more likely-intended target. */

/** Maps a resolved CREATE_* action (what DUPLICATE_OBJECT's own ACK
 * reports, per backend's DuplicateObject doc comment) to the SelectedKind
 * it represents -- used to select a freshly duplicated object without
 * depending on kindOf's session-map lookups, which wouldn't be populated
 * yet at the point in handleControlFrame's ACK case this runs (before
 * applyPatchToLocalMeta has had a chance to add the new entry). null for
 * anything DUPLICATE_OBJECT never resolves to (CREATE_ZONE -- zones are
 * excluded from duplicatableKinds server-side). */
function kindForCreateAction(action: string): SelectedKind | null {
  switch (action) {
    case "CREATE_TRACE":
      return "segment";
    case "CREATE_VIA":
      return "via";
    case "CREATE_GRAPHIC":
      return "graphic";
    case "CREATE_TEXT":
      return "text";
    case "CREATE_FOOTPRINT":
      return "footprint";
    default:
      return null;
  }
}

/**
 * Builds every hit-test entry (footprints, then session-created segments/
 * vias/graphics/text), tags each with its own real layer(s)
 * (HitTestEntry.layers -- realLayers.ts), and drops any entry real-layer
 * visibility currently hides (hittest.ts's filterVisibleEntries) BEFORE
 * constructing the SpatialGrid -- the simpler equivalent of threading a
 * hiddenLayers set into SpatialGrid.hitTest itself: this way SpatialGrid
 * needs zero changes, and resolveMarquee (which already reads from this
 * same returned `entries` array) gets the gating for free with no separate
 * change of its own.
 *
 * A footprint's own `layers` (footprintRelevantLayers) unions its pads'
 * copper side(s), its own silk side(s), and its own courtyard side(s) --
 * the locked "footprints stay one whole-bbox-clickable unit" design: it
 * becomes fully unselectable only once NONE of those are visible, not the
 * moment any single one is hidden. Segments/vias get copperGroupsForMask's
 * one-or-two-element group (OQ-5's "either F.Cu or B.Cu" rule for
 * inner/through-hole objects). Session-created graphics are always
 * Edge.Cuts (CREATE_GRAPHIC's own scope, see beginGraphicDraw). Text uses
 * classifyLayerName directly -- session-created text (the only kind with a
 * hit-test entry at all; pre-existing board_texts have never had one) is
 * always created with an explicit F.SilkS/B.SilkS layer (TextPlaceSettings),
 * so there's no footprint-flip fallback to apply here the way
 * computeTextPlacement needs for ref/value text.
 */
function buildHitGrid(
  footprints: FootprintMeta[],
  pads: Pad[],
  silk: SilkSegment[],
  courtyard: CourtyardSegment[],
  segments: Map<string, Segment>,
  vias: Map<string, Via>,
  graphics: Map<string, GraphicsSegment>,
  texts: Map<string, TextItem>,
  hiddenLayers: ReadonlySet<RealLayerId>,
): { grid: SpatialGrid; entries: HitTestEntry[] } {
  const entries: HitTestEntry[] = footprints.map((fp, i) => ({
    uuid: fp.uuid,
    bbox: computeFootprintBBox(fp, pads, silk),
    layerOrder: fp.flipped ? 0 : i,
    layers: footprintRelevantLayers(fp, pads, silk, courtyard),
  }));
  let i = 0;
  for (const [uuid, seg] of segments) {
    entries.push({ uuid, bbox: segmentBBox(seg), layerOrder: 100_000 + i++, layers: copperGroupsForMask(seg.layerMask) });
  }
  i = 0;
  for (const [uuid, via] of vias) {
    entries.push({ uuid, bbox: viaBBox(via), layerOrder: 200_000 + i++, layers: copperGroupsForMask(via.layerMask) });
  }
  i = 0;
  for (const [uuid, g] of graphics) {
    entries.push({ uuid, bbox: graphicBBox(g), layerOrder: 300_000 + i++, layers: ["Edge.Cuts"] });
  }
  i = 0;
  for (const [uuid, t] of texts) {
    entries.push({ uuid, bbox: textBBox(t), layerOrder: 400_000 + i++, layers: [classifyLayerName(t.layer)] });
  }
  const visible = filterVisibleEntries(entries, hiddenLayers);
  return { grid: new SpatialGrid(visible), entries: visible };
}

