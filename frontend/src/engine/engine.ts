import { Application, Container, FederatedPointerEvent, Graphics } from "pixi.js";
import { ProtocolClient, type DecodedBuffer } from "./protocol";
import {
  bakeArcs,
  bakeBoardText,
  bakeFootprintCourtyard,
  bakeFootprintGeometry,
  bakeFootprintMarkers,
  bakeFootprintText,
  bakeGraphics,
  bakeSelectionHighlight,
  bakeTraces,
  bakeVias,
  computeFootprintBBox,
  mirrorFootprintGeometry,
  parseArcs,
  parseGraphics,
  parsePads,
  parseSilk,
  parseTraces,
  parseVias,
  type Pad,
  type SilkSegment,
} from "./bake";
import { bakeZoneFillsChunked } from "./zones";
import { SpatialGrid, type HitTestEntry } from "./hittest";
import { DragSession } from "./lift";
import { KICAD_THEME } from "./theme";
import type { Action, BoardLoadMeta, ControlFrame, FootprintMeta, NackReason, Zone } from "../shared/protocol";

export type ConnectionState = "disconnected" | "connecting" | "connected";

/** The engine's own render groups (see PCBViewerEngine's layerVisibility
 * field doc comment for why this isn't the same thing as KiCad's per-file
 * layer list). */
export type RenderLayerName =
  | "outline"
  | "zones"
  | "traces"
  | "vias"
  | "arcs"
  | "footprints"
  | "courtyard"
  | "markers";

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
}

type Listener<T> = (payload: T) => void;

// EngineEventBus is the only channel between the engine and the React shell
// (§4.1). Events are coarse and throttled to <=10Hz; per-frame values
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
 * consequence of a frame tick (§4.1).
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
 *   font (§6.3, OQ-3) -- glyph shapes won't match KiCad exactly.
 * - Copper trace arcs (bakeArcs) render as a straight start-end chord, not
 *   their true curve -- see bakeArcs's own doc comment for why (no real
 *   corpus board has one to verify a flattening implementation against).
 * - A PATCH triggers a full re-bake (draws every footprint fresh, not just
 *   the moved one); ACK does not re-bake the whole board -- it applies the
 *   already-known-correct optimistic value locally instead (see
 *   moveSelected's doc comment), which is cheaper and is what NACK rolls
 *   back from (§6.6).
 */
export class PCBViewerEngine {
  readonly events = new EngineEventBus();
  private readonly app: Application;
  private readonly world: Container;
  private destroyed = false;

  private protocol: ProtocolClient | null = null;
  private meta: BoardLoadMeta | null = null;
  private pendingBuffers = new Map<number, DecodedBuffer>();
  private hitGrid: SpatialGrid | null = null;
  private readonly dragSession = new DragSession();
  private markersLayer: Graphics | null = null;
  private geometryLayer: Graphics | null = null;
  private courtyardLayer: Graphics | null = null;
  private selectionLayer: Graphics | null = null;
  private outlineLayer: Graphics | null = null;
  private zoneLayer: Container | null = null;
  /** The meta.zones array this.zoneLayer was built from (identity, not
   * value, comparison -- see addOrRebuildZoneLayer). */
  private zoneBakeSource: Zone[] | null = null;
  /** Bumped every time addOrRebuildZoneLayer starts a fresh zone bake;
   * lets a superseded in-flight bake notice it's stale (see zones.ts's
   * BakeZoneFillsOptions.shouldContinue doc comment). */
  private zoneBakeGeneration = 0;
  private tracesLayer: Graphics | null = null;
  private viasLayer: Graphics | null = null;
  private arcsLayer: Graphics | null = null;
  /** Per-group visibility for the sidebar's layers panel (§ui: "room for
   * expansion"). These are the engine's own render groups, not a 1:1 map
   * of KiCad's actual per-file layers (F.Cu/B.Cu/F.SilkS/... are all
   * still baked together within "footprints" -- see bakeFootprintGeometry)
   * -- Phase 1's renderer doesn't separate copper from silk within a
   * footprint, so this is the finest-grained toggle honestly available
   * today, not a claim of full per-KiCad-layer control. */
  private layerVisibility: Record<RenderLayerName, boolean> = {
    outline: true,
    zones: true,
    traces: true,
    vias: true,
    arcs: true,
    footprints: true,
    courtyard: true,
    markers: true,
  };
  /** Non-null while a net is highlighted from the sidebar's nets panel:
   * bakeTraces/bakeVias/bakeFootprintGeometry dim everything else instead
   * of just this one net, the same "brighten what matches, dim the rest"
   * idea KiCad's own net highlight uses (LAYER_RATSNEST aside, real KiCad
   * dims non-highlighted copper rather than hiding it outright). */
  private highlightedNetId: number | null = null;
  private decodedPads: Pad[] = [];
  private decodedSilk: SilkSegment[] = [];
  /** The dragged footprint's real pad/silk geometry, re-baked once at
   * local-origin (its own pos zeroed out, angle/flip preserved) so it's
   * already correctly rotated/mirrored -- pointermove then only ever sets
   * .position, never rebuilds the geometry (§4.2: transform only). */
  private hotGeometry: Graphics | null = null;

  private drag: {
    uuid: string;
    startWorld: { x: number; y: number };
    startPos: { x: number; y: number };
  } | null = null;

  /** An empty-space pointerdown pans the camera instead of lifting a
   * footprint. Screen-space (not world-space) deltas, since world.position
   * lives in the (unscaled) stage's coordinate space. */
  private pan: { startScreen: { x: number; y: number }; startPos: { x: number; y: number } } | null =
    null;
  private cameraInitialized = false;

  /** The one in-flight mutation whose optimistic local apply NACK would
   * need to roll back (§6.6: "NACK ... client rolls back to pre-drag
   * transform"). Cleared on ACK (the optimistic value was correct) or
   * NACK (rolled back). Phase 1 sends one mutation per gesture and this
   * engine only ever has one selection, so at most one is ever pending. */
  private pendingRollback: {
    seq: number;
    uuid: string;
    pos: [number, number, number];
    layer: string;
    flipped: boolean;
  } | null = null;

  private selectedUuid: string | null = null;
  private writeAccess = false;
  private docVersion = 0;

  private readonly wheelHandler = (ev: WheelEvent) => this.onWheel(ev);
  private readonly keydownHandler = (ev: KeyboardEvent) => this.onKeyDown(ev);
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
    this.ready = this.app
      .init({
        canvas,
        resizeTo: canvas.parentElement ?? window,
        antialias: true,
        // Real KiCad PCB editor background (LAYER_PCB_BACKGROUND, theme.ts)
        // -- not plain black.
        backgroundColor: KICAD_THEME.background,
      })
      .then(() => {
        this.app.stage.addChild(this.world);
        this.app.stage.eventMode = "static";
        this.app.stage.hitArea = this.app.screen;
        this.app.stage.on("pointerdown", (ev: FederatedPointerEvent) => this.onPointerDown(ev));
        this.app.stage.on("pointermove", (ev: FederatedPointerEvent) => this.onPointerMove(ev));
        this.app.stage.on("pointerup", (ev: FederatedPointerEvent) => this.onPointerUp(ev));
        this.app.stage.on("pointerupoutside", (ev: FederatedPointerEvent) => this.onPointerUp(ev));
        // Native DOM listener, not a Pixi FederatedWheelEvent: simpler and
        // the only way to reliably preventDefault() page scroll.
        canvas.addEventListener("wheel", this.wheelHandler, { passive: false });
        // On window, not the canvas: PixiJS's canvas isn't a focusable
        // element by default, so a canvas-scoped listener would never fire
        // without an explicit tabindex + click-to-focus dance. Matches how
        // a real placement editor's shortcuts work regardless of which
        // part of the page has focus.
        window.addEventListener("keydown", this.keydownHandler);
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
        const hadPendingRollback = this.pendingRollback?.seq === frame.seq;
        if (hadPendingRollback) this.pendingRollback = null;
        // MOVE/ROTATE/FLIP already applied their own result optimistically
        // (moveSelected/rotateSelected set pendingRollback for exactly the
        // seq this ACK answers); re-applying it here would just be a
        // harmless no-op, but doing it unconditionally would double the
        // rebake on every drag. UNDO/REDO never applied anything -- this
        // is their only chance to actually update the rendered board.
        if (!hadPendingRollback && frame.target_uuid && frame.action) {
          this.applyPatchToLocalMeta(frame.target_uuid, frame.action, frame.parameters ?? {});
          this.rebake();
        }
        break;
      }
      case "PATCH":
        this.docVersion = frame.doc_version;
        this.applyPatchToLocalMeta(frame.target_uuid, frame.action, frame.parameters);
        this.events.emit("docVersionChanged", frame.doc_version);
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

  /** Undoes moveSelected/rotateSelected's optimistic local apply (§6.6:
   * NACK "rolls back to pre-drag transform") if this NACK is for that
   * still-pending mutation. */
  private rollbackIfPending(nackSeq: number): void {
    if (!this.pendingRollback || this.pendingRollback.seq !== nackSeq || !this.meta) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.pendingRollback?.uuid);
    if (fp) {
      // Only a flip's optimistic apply touches decodedPads/decodedSilk (via
      // applyFlipTransform's mirrorFootprintGeometry call) -- move/rotate
      // never change `flipped`, so this only re-mirrors when undoing a
      // flip specifically, restoring the pre-flip local geometry.
      const undoingAFlip = fp.flipped !== this.pendingRollback.flipped;
      fp.pos = this.pendingRollback.pos;
      fp.layer = this.pendingRollback.layer;
      fp.flipped = this.pendingRollback.flipped;
      if (undoingAFlip) mirrorFootprintGeometry(fp, this.decodedPads, this.decodedSilk);
    }
    this.pendingRollback = null;
    this.rebake();
  }

  /** Applies KiCad's FLIP_COMPONENT transform to local footprint metadata
   * AND its cached pad/silk geometry (backend/internal/kicad/flip.go,
   * verified against real KiCad 7.0.11 source): x/y unchanged, angle ->
   * 180 - angle, layer swaps F.* <-> B.*, and mirrorFootprintGeometry
   * (bake.ts) mirrors decodedPads/decodedSilk over this footprint's own
   * pad_range/silk_range so rendering and hit-testing are correct
   * immediately, not just after a fresh BOARD_LOAD. */
  private applyFlipTransform(fp: FootprintMeta): void {
    fp.pos = [fp.pos[0], fp.pos[1], 180 - fp.pos[2]];
    fp.flipped = !fp.flipped;
    if (fp.layer.startsWith("F.")) fp.layer = "B." + fp.layer.slice(2);
    else if (fp.layer.startsWith("B.")) fp.layer = "F." + fp.layer.slice(2);
    mirrorFootprintGeometry(fp, this.decodedPads, this.decodedSilk);
  }

  /** Applies a server-reported mutation result (from a PATCH, or from an
   * ACK that had no optimistic apply of its own -- see handleControlFrame)
   * to the local copy of a footprint's metadata. action disambiguates
   * {} (FLIP_COMPONENT carries no parameters) from "nothing happened". */
  private applyPatchToLocalMeta(targetUuid: string, action: Action, parameters: unknown): void {
    if (!this.meta) return;
    const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
    if (!fp) return;
    const p = parameters as { x?: number; y?: number; angle?: number };
    switch (action) {
      case "MOVE_COMPONENT":
        if (p.x !== undefined && p.y !== undefined) fp.pos = [p.x, p.y, fp.pos[2]];
        break;
      case "ROTATE_COMPONENT":
        if (p.angle !== undefined) fp.pos = [fp.pos[0], fp.pos[1], p.angle];
        break;
      case "FLIP_COMPONENT":
        this.applyFlipTransform(fp);
        break;
    }
  }

  private roleBuffer(role: "traces" | "vias" | "pads" | "silk" | "graphics" | "arcs"): DecodedBuffer | undefined {
    const id = this.meta?.buffers.find((b) => b.role === role)?.id;
    return id !== undefined ? this.pendingBuffers.get(id) : undefined;
  }

  private rebake(): void {
    if (!this.meta) return;
    this.world.removeChildren();
    this.markersLayer = null; // removeChildren() above already dropped it
    this.geometryLayer = null;
    this.courtyardLayer = null;
    this.selectionLayer = null;
    this.outlineLayer = null;
    // zoneLayer is deliberately NOT reset here -- see addOrRebuildZoneLayer.
    this.tracesLayer = null;
    this.viasLayer = null;
    this.arcsLayer = null;

    const tracesBuf = this.roleBuffer("traces");
    const viasBuf = this.roleBuffer("vias");
    const padsBuf = this.roleBuffer("pads");
    const silkBuf = this.roleBuffer("silk");
    const graphicsBuf = this.roleBuffer("graphics");
    const arcsBuf = this.roleBuffer("arcs");
    this.decodedPads = padsBuf ? parsePads(padsBuf) : [];
    this.decodedSilk = silkBuf ? parseSilk(silkBuf) : [];

    // Board outline first (§4.2 layer order: outline/zones under copper).
    if (graphicsBuf) {
      this.outlineLayer = bakeGraphics(parseGraphics(graphicsBuf));
      this.world.addChild(this.outlineLayer);
    }
    this.addOrRebuildZoneLayer();
    if (tracesBuf) {
      this.tracesLayer = bakeTraces(parseTraces(tracesBuf), undefined, this.highlightedNetId);
      this.world.addChild(this.tracesLayer);
    }
    if (viasBuf) {
      this.viasLayer = bakeVias(parseVias(viasBuf), undefined, this.highlightedNetId);
      this.world.addChild(this.viasLayer);
    }
    if (arcsBuf) {
      this.arcsLayer = bakeArcs(parseArcs(arcsBuf), undefined, this.highlightedNetId);
      this.world.addChild(this.arcsLayer);
    }
    this.rebakeGeometry();
    this.rebakeMarkers();
    this.rebakeCourtyard();
    for (const t of bakeFootprintText(this.meta.footprints)) this.world.addChild(t);
    for (const t of bakeBoardText(this.meta.board_texts)) this.world.addChild(t);
    // Topmost: the selection highlight should read clearly over everything.
    this.rebakeSelectionHighlight();
    this.applyLayerVisibility();

    this.hitGrid = buildHitGrid(this.meta.footprints, this.decodedPads, this.decodedSilk);
    // Only the first bake of a given board gets auto-fit; a mutation's
    // rebake (moveSelected, PATCH, NACK rollback) must never reset the
    // user's own pan/zoom.
    if (!this.cameraInitialized) {
      this.fitToView();
      this.cameraInitialized = true;
    }
  }

  /**
   * Zone fill geometry is expensive to triangulate -- the large corpus
   * board's inner-copper-layer pours run to 100k+ vertices each (§4.6) --
   * but, unlike every other baked layer, it never changes for the life of
   * a session: Phase 1 has no zone/trace editing and the server never
   * recomputes fills mid-session (§9). So zoneLayer is built once per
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
    if (this.zoneLayer && this.zoneBakeSource === this.meta.zones) {
      this.world.addChild(this.zoneLayer);
      return;
    }
    this.zoneBakeSource = this.meta.zones;
    const layer = new Container();
    this.zoneLayer = layer;
    this.world.addChild(layer);
    const generation = ++this.zoneBakeGeneration;
    void bakeZoneFillsChunked(layer, this.meta.zones, this.pendingBuffers, {
      shouldContinue: () => generation === this.zoneBakeGeneration,
    }).catch((err: unknown) => {
      console.error("PCBViewerEngine: zone bake failed", err);
    });
  }

  /** Sidebar layers-panel entry point: toggles one of the engine's render
   * groups (RenderLayerName) on or off. Applied immediately, without a
   * full rebake -- just a `.visible` flip on the already-baked Graphics. */
  setLayerVisible(name: RenderLayerName, visible: boolean): void {
    this.layerVisibility[name] = visible;
    this.applyLayerVisibility();
  }

  private applyLayerVisibility(): void {
    if (this.outlineLayer) this.outlineLayer.visible = this.layerVisibility.outline;
    if (this.zoneLayer) this.zoneLayer.visible = this.layerVisibility.zones;
    if (this.tracesLayer) this.tracesLayer.visible = this.layerVisibility.traces;
    if (this.viasLayer) this.viasLayer.visible = this.layerVisibility.vias;
    if (this.arcsLayer) this.arcsLayer.visible = this.layerVisibility.arcs;
    if (this.geometryLayer) this.geometryLayer.visible = this.layerVisibility.footprints;
    if (this.courtyardLayer) this.courtyardLayer.visible = this.layerVisibility.courtyard;
    if (this.markersLayer) this.markersLayer.visible = this.layerVisibility.markers;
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

  /**
   * (Re)draws the real pad/silk geometry layer, optionally excluding one
   * footprint -- the other half of a drag lift, alongside rebakeMarkers
   * below. Uses the pads/silk already decoded by the last rebake() rather
   * than re-decoding the raw buffer on every drag frame.
   */
  private rebakeGeometry(excludeUuid?: string): void {
    if (!this.meta) return;
    if (this.geometryLayer) this.world.removeChild(this.geometryLayer);
    this.geometryLayer = bakeFootprintGeometry(
      this.meta.footprints,
      this.decodedPads,
      this.decodedSilk,
      excludeUuid,
      this.highlightedNetId,
    );
    this.world.addChild(this.geometryLayer);
  }

  /**
   * (Re)draws the footprint-marker layer, optionally excluding one
   * footprint -- the "remove from the baked layer" half of a drag lift
   * (§4.2). Never touches the camera (fitToView), unlike rebake(), so it's
   * safe to call mid-drag without the view jumping.
   */
  private rebakeMarkers(excludeUuid?: string): void {
    if (!this.meta) return;
    if (this.markersLayer) this.world.removeChild(this.markersLayer);
    const footprints = excludeUuid
      ? this.meta.footprints.filter((f) => f.uuid !== excludeUuid)
      : this.meta.footprints;
    this.markersLayer = bakeFootprintMarkers(footprints);
    this.world.addChild(this.markersLayer);
  }

  /** (Re)draws every footprint's courtyard-colored bbox outline, optionally
   * excluding one -- same drag-lift exclusion pattern as rebakeGeometry/
   * rebakeMarkers, so the actively-dragged footprint's outline doesn't lag
   * behind its moving geometry mid-drag (it simply isn't drawn until the
   * drag ends and the next rebake() picks it back up at its new position,
   * same as the origin marker already behaves during a drag). */
  private rebakeCourtyard(excludeUuid?: string): void {
    if (!this.meta) return;
    if (this.courtyardLayer) this.world.removeChild(this.courtyardLayer);
    this.courtyardLayer = bakeFootprintCourtyard(this.meta.footprints, this.decodedPads, this.decodedSilk, excludeUuid);
    this.world.addChild(this.courtyardLayer);
  }

  /** (Re)draws the selected footprint's highlight outline, or clears it if
   * nothing is selected (or the selection is the one being excluded, e.g.
   * mid-drag -- see rebakeCourtyard's doc comment for why that lag is
   * acceptable rather than updated every pointermove). */
  private rebakeSelectionHighlight(excludeUuid?: string): void {
    if (this.selectionLayer) {
      this.world.removeChild(this.selectionLayer);
      this.selectionLayer = null;
    }
    if (!this.selectedUuid || this.selectedUuid === excludeUuid || !this.meta) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    this.selectionLayer = bakeSelectionHighlight(fp, this.decodedPads, this.decodedSilk);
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

    const bounds = this.world.getLocalBounds();
    if (bounds.width <= 0 || bounds.height <= 0) return;

    const screen = this.app.screen;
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
  }

  private onPointerDown(ev: FederatedPointerEvent): void {
    if (!this.hitGrid) return;
    const local = this.world.toLocal(ev.global);
    const hit = this.hitGrid.hitTest(local.x, local.y);
    this.selectedUuid = hit?.uuid ?? null;
    this.events.emit("selectionChanged", hit ? [hit.uuid] : []);

    if (!hit || !this.writeAccess || !this.meta) {
      // Empty space (or a hit this session can't mutate): pan instead of
      // lifting a footprint. Read-only sessions can still look around.
      // Selection may still have changed (e.g. selecting in a read-only
      // session), so draw/clear the highlight normally -- no drag follows.
      this.rebakeSelectionHighlight();
      this.pan = {
        startScreen: { x: ev.global.x, y: ev.global.y },
        startPos: { x: this.world.position.x, y: this.world.position.y },
      };
      return;
    }
    const fp = this.meta.footprints.find((f) => f.uuid === hit.uuid);
    if (!fp) return;

    if (fp.locked) {
      // Selectable (so the inspector can show its locked state) but never
      // lifted: dragging it would only produce a guaranteed
      // NACK{reason:"locked"} after a round trip. Skipping the lift avoids
      // that round trip and the optimistic-then-snap-back flash entirely.
      this.rebakeSelectionHighlight();
      this.events.emit("mutationRejected", { reason: "locked" });
      this.pan = {
        startScreen: { x: ev.global.x, y: ev.global.y },
        startPos: { x: this.world.position.x, y: this.world.position.y },
      };
      return;
    }

    this.drag = { uuid: hit.uuid, startWorld: { x: local.x, y: local.y }, startPos: { x: fp.pos[0], y: fp.pos[1] } };
    this.rebakeGeometry(hit.uuid); // lift: remove this footprint's real geometry...
    this.rebakeMarkers(hit.uuid); // ...and its marker, from the baked layers
    this.rebakeCourtyard(hit.uuid); // ...and its courtyard outline
    // Highlight excluded during the drag itself (see rebakeCourtyard's doc
    // comment); moveSelected/rotateSelected's own rebake() at drop redraws
    // it at the new position.
    this.rebakeSelectionHighlight(hit.uuid);
    // Re-bake just this footprint's own pads/silk at local origin (pos
    // zeroed, angle/flip kept) so the lifted copy is already correctly
    // rotated/mirrored; dragging only ever moves the container from here.
    const liftedFp: FootprintMeta = { ...fp, pos: [0, 0, fp.pos[2]] };
    this.hotGeometry = bakeFootprintGeometry(
      [liftedFp],
      this.decodedPads,
      this.decodedSilk,
      undefined,
      this.highlightedNetId,
    );
    this.hotGeometry.position.set(fp.pos[0], fp.pos[1]);
    this.world.addChild(this.hotGeometry);
  }

  /** pointermove during a footprint drag transforms only (§4.2: no
   * geometry recomputation) -- it moves this.hotGeometry, nothing else.
   * During a pan, it's the camera (this.world.position) that moves. */
  private onPointerMove(ev: FederatedPointerEvent): void {
    if (this.drag && this.hotGeometry) {
      const local = this.world.toLocal(ev.global);
      this.hotGeometry.position.set(
        this.drag.startPos.x + (local.x - this.drag.startWorld.x),
        this.drag.startPos.y + (local.y - this.drag.startWorld.y),
      );
      return;
    }
    if (this.pan) {
      this.world.position.set(
        this.pan.startPos.x + (ev.global.x - this.pan.startScreen.x),
        this.pan.startPos.y + (ev.global.y - this.pan.startScreen.y),
      );
    }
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
  }

  /** pointerup ends the gesture: one MOVE_COMPONENT for the whole drag
   * (§6.5), then the hot geometry is dropped -- moveSelected's own rebake
   * (via the optimistic apply) redraws the real layers at the new
   * position, so there is no separate "un-lift" step here. */
  private onPointerUp(ev: FederatedPointerEvent): void {
    if (this.pan) {
      this.pan = null;
      return;
    }
    if (!this.drag) return;
    const local = this.world.toLocal(ev.global);
    const dx = local.x - this.drag.startWorld.x;
    const dy = local.y - this.drag.startWorld.y;
    const uuid = this.drag.uuid;

    this.drag = null;
    if (this.hotGeometry) {
      this.world.removeChild(this.hotGeometry);
      this.hotGeometry = null;
    }

    if (dx === 0 && dy === 0) {
      // Pure click, nothing to send: undo the lift on both layers.
      this.rebakeGeometry();
      this.rebakeMarkers();
      return;
    }
    this.moveSelected(dx, dy, uuid);
  }

  /**
   * Sends one MOVE_COMPONENT for the current selection (§6.5: one mutation
   * per gesture). snapEnabled matches the modifier-key contract in §4.4.
   *
   * Applies the snapped result to the local view immediately (optimistic;
   * §6.6's NACK row -- "client rolls back to pre-drag transform" -- only
   * makes sense if something was applied before the round-trip completed)
   * rather than waiting for ACK/PATCH, since a full rebake only happens on
   * PATCH (another session's mutation) -- ACK alone never re-bakes, so
   * without this the moved footprint would visually snap back to its old
   * position the instant the drag ends. handleControlFrame rolls this back
   * on NACK.
   */
  moveSelected(dx: number, dy: number, targetUuid = this.selectedUuid, snapEnabled = true): void {
    if (!targetUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
    if (!fp) return;
    if (fp.locked) {
      this.events.emit("mutationRejected", { reason: "locked" });
      return;
    }
    const prevPos = [...fp.pos] as [number, number, number];
    const { x, y } = this.dragSession.computePosition(
      { x: fp.pos[0], y: fp.pos[1] },
      { x: dx, y: dy },
      snapEnabled,
    );
    fp.pos = [x, y, fp.pos[2]];
    this.rebake();
    const seq = this.protocol.send("MOVE_COMPONENT", targetUuid, { x, y }, this.docVersion);
    this.pendingRollback = { seq, uuid: targetUuid, pos: prevPos, layer: fp.layer, flipped: fp.flipped };
  }

  /** Same optimistic-apply/rollback shape as moveSelected -- see its doc
   * comment. */
  rotateSelected(deltaAngle: number, snapEnabled = true): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    if (fp.locked) {
      this.events.emit("mutationRejected", { reason: "locked" });
      return;
    }
    const prevPos = [...fp.pos] as [number, number, number];
    const angle = this.dragSession.computeAngle(fp.pos[2], deltaAngle, snapEnabled);
    fp.pos = [fp.pos[0], fp.pos[1], angle];
    this.rebake();
    const seq = this.protocol.send("ROTATE_COMPONENT", this.selectedUuid, { angle }, this.docVersion);
    this.pendingRollback = {
      seq,
      uuid: this.selectedUuid,
      pos: prevPos,
      layer: fp.layer,
      flipped: fp.flipped,
    };
  }

  /** Same optimistic-apply/rollback shape as moveSelected/rotateSelected --
   * see moveSelected's doc comment. FLIP_COMPONENT carries no parameters
   * (§6.5): the server already knows the target's current state, so
   * nothing needs sending beyond the target_uuid. */
  flipSelected(): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    if (fp.locked) {
      this.events.emit("mutationRejected", { reason: "locked" });
      return;
    }
    const prevPos = [...fp.pos] as [number, number, number];
    const prevLayer = fp.layer;
    const prevFlipped = fp.flipped;
    this.applyFlipTransform(fp);
    this.rebake();
    const seq = this.protocol.send("FLIP_COMPONENT", this.selectedUuid, {}, this.docVersion);
    this.pendingRollback = {
      seq,
      uuid: this.selectedUuid,
      pos: prevPos,
      layer: prevLayer,
      flipped: prevFlipped,
    };
  }

  undo(): void {
    if (!this.protocol || !this.writeAccess) return;
    this.protocol.send("UNDO", undefined, {}, this.docVersion);
  }

  redo(): void {
    if (!this.protocol || !this.writeAccess) return;
    this.protocol.send("REDO", undefined, {}, this.docVersion);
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
    this.protocol?.disconnect();
    this.app.destroy(true);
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
    if (ev.ctrlKey || ev.metaKey || ev.altKey) return;
    const target = ev.target as HTMLElement | null;
    if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return;

    switch (ev.key.toLowerCase()) {
      case "r":
        this.rotateSelected(ev.shiftKey ? -90 : 90);
        ev.preventDefault();
        break;
      case "f":
        this.flipSelected();
        ev.preventDefault();
        break;
    }
  }
}

/** Builds the hit-test grid from each footprint's CURRENT world-space bbox,
 * recomputed from its real pad/silk geometry (computeFootprintBBox) rather
 * than the stale FootprintMeta.bbox field, which is never updated after a
 * move/rotate/flip -- see that function's doc comment for why this matters. */
function buildHitGrid(footprints: FootprintMeta[], pads: Pad[], silk: SilkSegment[]): SpatialGrid {
  const entries: HitTestEntry[] = footprints.map((fp, i) => ({
    uuid: fp.uuid,
    bbox: computeFootprintBBox(fp, pads, silk),
    layerOrder: fp.flipped ? 0 : i,
  }));
  return new SpatialGrid(entries);
}
