import { Application, Container, FederatedPointerEvent, Graphics, TilingSprite, Texture } from "pixi.js";
import type { Schematic, SchSymbolInstance } from "../../ui/api";
import {
  bakeJunctions,
  bakeNoConnects,
  bakeSheets,
  bakeSymbolInstance,
  bakeWires,
  makeFreeText,
  makeLabelText,
  makeSymbolFieldTexts,
} from "./bake";
import { symbolWorldBBox, pointBBox, wireBBox } from "./hitbbox";
import { SpatialGrid, type HitTestEntry } from "../hittest";
import { SCH_THEME } from "./theme";
import { KICAD_THEME } from "../theme";
import { pickGridSpacingMm, positiveMod } from "../grid";
import { runSchematicLiveChecks } from "./liveChecks";
import type { Violation } from "../../shared/violations";
import { SchProtocolClient, type SchematicLoadPayload } from "./protocol";
import { contentBounds } from "../contentBounds";
import type {
  CreateJunctionParams,
  CreateLabelParams,
  CreateNoConnectParams,
  CreateSymbolParams,
  CreateWireParams,
  MirrorSymbolParams,
  MoveSymbolParams,
  NackReason,
  RotateSymbolParams,
  SchAction,
  SchControlFrame,
  SchEditObjectParams,
} from "../../shared/protocol";

/** Which pointer gesture the canvas is currently interpreting
 * (docs/architecture/schematic-editor.md's "The real action set"). Tool
 * state lives in the engine, not React, matching ../engine.ts's own
 * engine/UI split rule. */
export type SchToolMode = "select" | "wire" | "junction" | "no_connect" | "label" | "symbol";

/** What kind of object is currently selected -- disambiguates a symbol
 * instance (draggable, has MOVE/ROTATE/MIRROR/EDIT_OBJECT reference/value)
 * from a wire/junction/label/no_connect (no move mutation; only
 * DELETE_OBJECT, plus EDIT_OBJECT text for a label). */
export type SchSelectedKind = "symbol" | "wire" | "junction" | "label" | "no_connect";

export type ConnectionState = "disconnected" | "connecting" | "connected";

export interface SchEngineEvents {
  selectionChanged: string[];
  docVersionChanged: number;
  connectionStateChanged: ConnectionState;
  leaseChanged: boolean;
  mutationRejected: { reason: NackReason; detail?: string };
  toolModeChanged: SchToolMode;
  /** Cursor world position in mm, throttled to <=10Hz like every other
   * event here (mirrors ../engine.ts's own cursorMoved). `null` when the
   * pointer leaves the canvas. */
  cursorMoved: { xMm: number; yMm: number } | null;
  /** Fired at the end of every rebakeInternal() with the current live
   * (client-side) ERC findings (./liveChecks.ts) -- advisory only, mirrors
   * ../engine.ts's own liveViolationsChanged. */
  liveViolationsChanged: Violation[];
  /** The Place Label tool was clicked at this world position (mm) -- the UI
   * asks for the label text and calls createLabel, instead of the engine
   * opening a blocking native prompt. */
  labelTextRequested: { x: number; y: number };
}

type Listener<T> = (payload: T) => void;

class SchEngineEventBus {
  private listeners = new Map<keyof SchEngineEvents, Set<Listener<unknown>>>();

  on<K extends keyof SchEngineEvents>(event: K, listener: Listener<SchEngineEvents[K]>): () => void {
    const set = this.listeners.get(event) ?? new Set<Listener<unknown>>();
    this.listeners.set(event, set);
    set.add(listener as Listener<unknown>);
    return () => set.delete(listener as Listener<unknown>);
  }

  emit<K extends keyof SchEngineEvents>(event: K, payload: SchEngineEvents[K]): void {
    this.listeners.get(event)?.forEach((listener) => listener(payload));
  }
}

interface Point {
  x: number;
  y: number;
}

const canvasLifecycle = new WeakMap<HTMLCanvasElement, Promise<void>>();

/**
 * SchematicViewerEngine owns the schematic canvas, the PixiJS render loop,
 * and (as of Phase 3 slice 2) the schematic WS authoring protocol. Pure
 * TypeScript, no React import (../engine.ts's own engine/UI split rule, applied here).
 *
 * Simplification versus ../engine.ts's PCB engine, deliberate given this
 * format's much smaller scale (NFR target: 200 symbols, <=1.0s open, no
 * per-frame drag budget to protect): rather than hand-applying each
 * PATCH's delta to the live scene, every mutation that isn't a live
 * drag/rotate/mirror gesture (any CREATE_ action, DELETE_OBJECT, EDIT_OBJECT, UNDO, REDO,
 * a PATCH from another connection, or a RESYNC) triggers a full re-fetch
 * of the current schematic (GET /api/projects/{id}/schematic, the same
 * plain-HTTP endpoint Slice 1's read-only viewer already uses) and a full
 * rebake. A live drag/rotate/mirror gesture instead moves/rotates/scales
 * just that one symbol's own Container directly for immediate visual
 * feedback, reconciled by the same full refresh once the gesture's own
 * mutation is ACK'd (or reverted to its pre-gesture transform on NACK).
 */
export class SchematicViewerEngine {
  readonly events = new SchEngineEventBus();
  private readonly app: Application;
  private readonly world: Container;
  private readonly canvas: HTMLCanvasElement;
  private readonly ready: Promise<boolean>;
  private destroyed = false;
  private cameraInitialized = false;

  private protocol: SchProtocolClient | null = null;
  private docVersion = 0;
  /** Commands sent whose ACK/NACK hasn't arrived. Each accepted command bumps
   * the server's doc_version by one and a command is rejected unless it
   * carries the current version, so a second command sent before the first
   * is ACKed (a held key, a quick double click) would otherwise go out with
   * a stale version and force a resync that drops it. docVersion is kept
   * optimistically ahead by this many. */
  private inFlight = 0;
  private writeAccessValue = false;
  private schematic: Schematic | null = null;

  private toolMode: SchToolMode = "select";
  private symbolToPlace: string | null = null;
  private wireStart: Point | null = null;

  private hitGrid: SpatialGrid | null = null;
  private kindByUuid = new Map<string, SchSelectedKind>();
  private symbolContainers = new Map<string, Container>();
  private selectedUuid: string | null = null;

  private isPanning = false;
  private lastPointer: Point | null = null;
  private readonly wheelHandler = (ev: WheelEvent) => this.onWheel(ev);
  private readonly keyHandler = (ev: KeyboardEvent) => this.onKeyDown(ev);

  private dragTargetUuid: string | null = null;
  private dragPointerStart: Point | null = null;
  private dragSymbolStart: Point | null = null;
  private dragMoved = false;

  /** Screen-space alignment grid, mirroring ../engine.ts's own gridSprite
   * (see its doc comment for why it's an app.stage child, not a world
   * child). null until the first updateGrid() call. */
  private gridSprite: TilingSprite | null = null;
  private gridTexture: Texture | null = null;
  /** Last time cursorMoved was emitted (performance.now(), ms) -- caps the
   * event to <=10Hz per the event-bus contract above. */
  private lastCursorEmit = 0;

  constructor(canvas: HTMLCanvasElement) {
    this.canvas = canvas;
    this.app = new Application();
    this.world = new Container();

    const priorTeardown = canvasLifecycle.get(canvas) ?? Promise.resolve();
    this.ready = priorTeardown
      .then(() =>
        this.app.init({
          canvas,
          resizeTo: canvas.parentElement ?? window,
          antialias: true,
          backgroundColor: SCH_THEME.background,
        }),
      )
      .then(() => {
        if (this.destroyed) return true;
        this.gridSprite = new TilingSprite({
          texture: this.gridDotTexture(),
          width: this.app.screen.width,
          height: this.app.screen.height,
        });
        this.gridSprite.eventMode = "none";
        this.app.stage.addChildAt(this.gridSprite, 0);
        this.app.stage.addChild(this.world);
        this.app.stage.eventMode = "static";
        this.app.stage.hitArea = this.app.screen;
        this.app.stage.on("pointerdown", (ev: FederatedPointerEvent) => this.onPointerDown(ev));
        this.app.stage.on("pointermove", (ev: FederatedPointerEvent) => this.onPointerMove(ev));
        this.app.stage.on("pointerup", () => this.onPointerUp());
        this.app.stage.on("pointerupoutside", () => this.onPointerUp());
        this.app.stage.on("pointerleave", () => this.events.emit("cursorMoved", null));
        canvas.addEventListener("wheel", this.wheelHandler, { passive: false });
        window.addEventListener("keydown", this.keyHandler);
        this.updateGrid();
        return true;
      })
      .catch((err: unknown) => {
        console.error("SchematicViewerEngine: PixiJS init failed", err);
        return false;
      });
  }

  /** Opens the live authoring WS connection (Phase 3 slice 2). Call this
   * instead of load() for an editable session; load() remains for a
   * caller that only ever wants read-only rendering (e.g. a future
   * read-only share link) with no WS connection at all. */
  connect(url: string): void {
    this.protocol = new SchProtocolClient({
      onSchematicLoad: (payload) => void this.handleSchematicLoad(payload),
      onControlFrame: (frame) => void this.handleControlFrame(frame),
      onConnectionStateChanged: (state) => this.events.emit("connectionStateChanged", state),
    });
    this.protocol.connect(url);
  }

  /** Read-only load path (Slice 1's original entrypoint, kept for a caller
   * with no WS session at all). */
  async load(sch: Schematic): Promise<void> {
    const ok = await this.ready;
    if (!ok || this.destroyed) return;
    this.schematic = sch;
    await this.rebakeInternal();
  }

  private async handleSchematicLoad(payload: SchematicLoadPayload): Promise<void> {
    // Same gate load() applies above -- missing here until this fix, and a
    // real, reachable race: the live WS session's first SCHEMATIC_LOAD
    // message can arrive before PixiJS's async app.init() resolves,
    // especially when the schematic was created moments earlier server-side
    // (no symbol-lib/DB round trip left to do) so the message beats a
    // browser canvas/WebGL init that always takes some real time. Without
    // this, rebakeInternal()'s first-load fitToView() throws on
    // this.app.screen being undefined -- found via real browser
    // verification of the new "create blank project + blank schematic,
    // then open the live schematic directly" dashboard flow, which made
    // this previously-rare timing race fire on every single click instead
    // of only occasionally.
    const ok = await this.ready;
    if (!ok || this.destroyed) return;
    this.docVersion = payload.doc_version;
    this.inFlight = 0;
    this.schematic = payload.schematic;
    this.events.emit("docVersionChanged", this.docVersion);
    await this.rebakeInternal();
  }

  private handleControlFrame(frame: SchControlFrame): void {
    switch (frame.type) {
      case "LEASE":
        this.writeAccessValue = frame.write_access;
        this.events.emit("leaseChanged", frame.write_access);
        return;
      case "ACK":
        this.inFlight = Math.max(0, this.inFlight - 1);
        if (frame.doc_version) this.docVersion = frame.doc_version + this.inFlight;
        this.events.emit("docVersionChanged", this.docVersion);
        if (frame.action && frame.action !== "MOVE_SYMBOL" && frame.action !== "ROTATE_SYMBOL" && frame.action !== "MIRROR_SYMBOL") {
          this.refreshFromServer();
        }
        return;
      case "NACK":
        this.inFlight = Math.max(0, this.inFlight - 1);
        this.events.emit("mutationRejected", { reason: frame.reason, detail: frame.detail });
        this.revertPendingGesture();
        return;
      case "PATCH":
        this.docVersion = frame.doc_version + this.inFlight;
        this.events.emit("docVersionChanged", this.docVersion);
        this.refreshFromServer();
        return;
      case "RESYNC":
        this.inFlight = 0;
        // The server's own sendSchematicLoad follows a RESYNC automatically
        // (schematic_router.go's HandleEnvelope) -- nothing to do here but
        // wait for the SCHEMATIC_LOAD frame that's already coming.
        return;
      case "ERROR":
        console.error("SchematicViewerEngine: server ERROR", frame.code, frame.detail);
        return;
      case "SAVED":
        return;
    }
  }

  /** Refreshes the view model to reflect the LIVE session's current state
   * by reconnecting the WS connection -- schematic_router.go's own Attach
   * always sends a fresh SCHEMATIC_LOAD built from the in-memory
   * schsession.Session (sendSchematicLoad's own doc comment), which is
   * exactly what's needed here.
   *
   * This does NOT use GET /api/projects/{id}/schematic (Slice 1's
   * plain-HTTP endpoint, still used only for the initial "does this
   * project have a schematic at all" check in SchematicViewer.tsx): that
   * endpoint reads the durably-*saved* blob (sch_uri on the projects row),
   * which only changes on an explicit Save. Every CREATE_ action, DELETE_OBJECT,
   * EDIT_OBJECT, UNDO, REDO mutation is applied to the *live in-memory*
   * session only until the user saves, so refetching from that endpoint
   * after an ACK would silently show stale data missing every uncommitted
   * mutation -- a real bug this slice's own browser verification caught
   * (a placed symbol never appeared on screen; verified via WS frame
   * logging that CREATE_SYMBOL's ACK was correct and the mutation was
   * real, but the client-side refresh path was reading the wrong source
   * of truth).
   *
   * Sends a RELOAD request over the SAME still-open connection
   * (SchProtocolClient.requestReload / ws.SchematicRouter's own
   * HandleMessage) rather than reconnecting -- an earlier draft
   * disconnected and reconnected here, which hit two real bugs caught by
   * browser verification, not reasoning about the design alone: (1) a
   * fresh SchProtocolClient's seq counter restarts at 1, colliding with
   * schematic_commands' (project_id, seq) primary key against a seq
   * already logged by the very mutation that triggered this refresh
   * (Postgres unique-constraint violation, NACK invalid_params); (2) even
   * after fixing seq to persist across reconnects, the reconnect itself
   * raced the OLD connection's asynchronous lease release (HandleClose ->
   * Detach) against the NEW connection's lease Acquire, intermittently
   * leaving the client stuck read-only after its own successful mutation.
   * RELOAD sidesteps both: no new connection, no seq reset, no lease
   * touched at all. */
  private refreshFromServer(): void {
    this.protocol?.requestReload();
  }

  private revertPendingGesture(): void {
    if (this.dragTargetUuid && this.dragSymbolStart) {
      const container = this.symbolContainers.get(this.dragTargetUuid);
      if (container) container.position.set(this.dragSymbolStart.x, this.dragSymbolStart.y);
    }
    this.dragTargetUuid = null;
    this.dragPointerStart = null;
    this.dragSymbolStart = null;
  }

  private async rebakeInternal(): Promise<void> {
    const sch = this.schematic;
    if (!sch) return;

    this.world.removeChildren();
    this.symbolContainers.clear();
    this.kindByUuid.clear();
    const hitEntries: HitTestEntry[] = [];

    const lines = new Graphics();
    bakeWires(lines, sch.wires);
    bakeJunctions(lines, sch.junctions);
    bakeNoConnects(lines, sch.no_connects);
    bakeSheets(lines, sch.sheets);
    this.world.addChild(lines);

    for (const w of sch.wires ?? []) {
      this.kindByUuid.set(w.uuid, "wire");
      hitEntries.push({ uuid: w.uuid, bbox: wireBBox(w.x1, w.y1, w.x2, w.y2), layerOrder: 0 });
    }
    for (const j of sch.junctions ?? []) {
      this.kindByUuid.set(j.uuid, "junction");
      hitEntries.push({ uuid: j.uuid, bbox: pointBBox(j.x, j.y), layerOrder: 1 });
    }
    for (const nc of sch.no_connects ?? []) {
      this.kindByUuid.set(nc.uuid, "no_connect");
      hitEntries.push({ uuid: nc.uuid, bbox: pointBBox(nc.x, nc.y), layerOrder: 1 });
    }
    for (const l of sch.labels ?? []) {
      this.kindByUuid.set(l.uuid, "label");
      hitEntries.push({ uuid: l.uuid, bbox: pointBBox(l.x, l.y, 2), layerOrder: 1 });
      this.world.addChild(makeLabelText(l));
    }
    for (const t of sch.texts ?? []) this.world.addChild(makeFreeText(t));

    for (const sym of sch.symbols ?? []) {
      const def = sch.symbol_defs?.[sym.lib_id];
      if (!def) continue; // unresolved lib_id (schview.Extract's own disclosed gap) -- see ../engine's load() comment
      const container = bakeSymbolInstance(sym, def);
      this.world.addChild(container);
      this.symbolContainers.set(sym.uuid, container);
      this.kindByUuid.set(sym.uuid, "symbol");
      const symBBox = symbolWorldBBox(sym, def);
      hitEntries.push({ uuid: sym.uuid, bbox: symBBox, layerOrder: 2 });
      for (const t of makeSymbolFieldTexts(sym, symBBox)) this.world.addChild(t);
    }

    this.hitGrid = new SpatialGrid(hitEntries, 5);

    this.events.emit(
      "liveViolationsChanged",
      runSchematicLiveChecks(sch.symbols ?? [], sch.labels ?? []),
    );

    if (!this.cameraInitialized) {
      this.fitToView();
      this.cameraInitialized = true;
    }
  }

  fitToView(): void {
    const parent = this.canvas.parentElement;
    if (parent && (parent.clientWidth !== this.app.screen.width || parent.clientHeight !== this.app.screen.height)) {
      this.app.renderer.resize(parent.clientWidth, parent.clientHeight);
    }
    const bounds = contentBounds(this.world);
    const screen = this.app.screen;
    if (screen.width <= 0 || screen.height <= 0) return;
    if (!bounds || bounds.width <= 0 || bounds.height <= 0) {
      // Nothing placed yet: frame the working area of a default A4 sheet
      // (KiCad's default page, 297 x 210 mm) -- a 160 x 110 mm window around
      // its upper-left-center -- so the first symbol lands at a usable size
      // instead of at 1 px per mm, where a resistor is a few pixels tall.
      const scale = Math.min((screen.width * 0.9) / 160, (screen.height * 0.9) / 110);
      this.world.scale.set(scale);
      this.world.position.set(screen.width / 2 - 110 * scale, screen.height / 2 - 80 * scale);
      this.updateGrid();
      return;
    }
    const margin = 0.9;
    // A handful of symbols would otherwise zoom until one fills the canvas;
    // cap the fit so a small design stays at a comfortable working scale.
    const MAX_FIT_PX_PER_MM = 10;
    const scale = Math.min(
      (screen.width * margin) / bounds.width,
      (screen.height * margin) / bounds.height,
      MAX_FIT_PX_PER_MM,
    );
    this.world.scale.set(scale);
    this.world.position.set(
      screen.width / 2 - (bounds.x + bounds.width / 2) * scale,
      screen.height / 2 - (bounds.y + bounds.height / 2) * scale,
    );
    this.updateGrid();
  }

  /** Pans (without rescaling) so world point (x, y) is centered on screen
   * -- mirrors ../engine.ts's PCBViewerEngine.centerOn, used by an ERC/DRC-
   * style violation list to "jump to this location" without selecting
   * anything (most violation kinds name no single canvas object). */
  centerOn(x: number, y: number): void {
    const screen = this.app.screen;
    const scale = this.world.scale.x;
    this.world.position.set(screen.width / 2 - x * scale, screen.height / 2 - y * scale);
    this.updateGrid();
  }

  // --- Tool mode -------------------------------------------------------

  get currentToolMode(): SchToolMode {
    return this.toolMode;
  }

  setToolMode(mode: SchToolMode): void {
    this.toolMode = mode;
    this.wireStart = null;
    this.events.emit("toolModeChanged", mode);
  }

  setSymbolToPlace(symbolId: string | null): void {
    this.symbolToPlace = symbolId;
  }

  get hasWriteAccess(): boolean {
    return this.writeAccessValue;
  }

  get currentDocVersion(): number {
    return this.docVersion;
  }

  // --- Pointer handling --------------------------------------------------

  private screenToWorld(ev: FederatedPointerEvent): Point {
    return this.world.toLocal({ x: ev.global.x, y: ev.global.y });
  }

  private onPointerDown(ev: FederatedPointerEvent): void {
    const world = this.screenToWorld(ev);

    if (this.toolMode === "symbol" && this.symbolToPlace) {
      this.createSymbol(this.symbolToPlace, world.x, world.y);
      return;
    }
    if (this.toolMode === "wire") {
      if (!this.wireStart) {
        this.wireStart = world;
      } else {
        this.createWire(this.wireStart.x, this.wireStart.y, world.x, world.y);
        this.wireStart = world; // chain the next segment from this endpoint, matching KiCad's own wire tool
      }
      return;
    }
    if (this.toolMode === "junction") {
      this.createJunction(world.x, world.y);
      return;
    }
    if (this.toolMode === "no_connect") {
      this.createNoConnect(world.x, world.y);
      return;
    }
    if (this.toolMode === "label") {
      this.events.emit("labelTextRequested", { x: world.x, y: world.y });
      return;
    }

    // select mode: hit-test, and if a symbol was hit, begin a drag.
    const hit = this.hitGrid?.hitTest(world.x, world.y) ?? null;
    this.selectedUuid = hit?.uuid ?? null;
    this.events.emit("selectionChanged", hit ? [hit.uuid] : []);

    if (hit && this.kindByUuid.get(hit.uuid) === "symbol" && this.writeAccessValue) {
      const container = this.symbolContainers.get(hit.uuid);
      if (container) {
        this.dragTargetUuid = hit.uuid;
        this.dragPointerStart = world;
        this.dragSymbolStart = { x: container.position.x, y: container.position.y };
        this.dragMoved = false;
        return;
      }
    }

    // Nothing draggable hit: fall back to panning the canvas.
    this.isPanning = true;
    this.lastPointer = { x: ev.global.x, y: ev.global.y };
  }

  private onPointerMove(ev: FederatedPointerEvent): void {
    if (this.dragTargetUuid && this.dragPointerStart && this.dragSymbolStart) {
      const world = this.screenToWorld(ev);
      const dx = world.x - this.dragPointerStart.x;
      const dy = world.y - this.dragPointerStart.y;
      if (Math.abs(dx) > 1e-6 || Math.abs(dy) > 1e-6) this.dragMoved = true;
      const container = this.symbolContainers.get(this.dragTargetUuid);
      if (container) container.position.set(this.dragSymbolStart.x + dx, this.dragSymbolStart.y + dy);
      return;
    }

    if (this.isPanning && this.lastPointer) {
      const dx = ev.global.x - this.lastPointer.x;
      const dy = ev.global.y - this.lastPointer.y;
      this.world.position.x += dx;
      this.world.position.y += dy;
      this.lastPointer = { x: ev.global.x, y: ev.global.y };
      this.updateGrid();
      return;
    }

    this.emitCursorMoved(this.screenToWorld(ev));
  }

  private emitCursorMoved(world: Point | null): void {
    const now = performance.now();
    if (now - this.lastCursorEmit < 100) return;
    this.lastCursorEmit = now;
    this.events.emit("cursorMoved", world ? { xMm: world.x, yMm: world.y } : null);
  }

  /** A single dot rendered once via generateTexture and tiled by
   * gridSprite -- see ../engine.ts's own gridDotTexture doc comment for why
   * a static canvas bitmap is used instead of renderer.generateTexture(). */
  private gridDotTexture(): Texture {
    if (!this.gridTexture) {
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

  /** Recomputes the grid's tile scale/offset from the current camera --
   * called after every pan/zoom, mirroring ../engine.ts's own updateGrid.
   * Base spacing is KiCad's real default schematic grid, 1.27mm/50mil (see
   * bake.ts's own label-font-size comment for the same cited value). */
  private updateGrid(): void {
    if (!this.gridSprite) return;
    const screen = this.app.screen;
    this.gridSprite.width = screen.width;
    this.gridSprite.height = screen.height;
    if (this.world.scale.x <= 0) return;

    const TILE_PX = 32;
    const spacingMm = pickGridSpacingMm(this.world.scale.x, 1.27);
    const spacingPx = spacingMm * this.world.scale.x;
    this.gridSprite.tileScale.set(spacingPx / TILE_PX);
    this.gridSprite.tilePosition.set(
      positiveMod(this.world.position.x, spacingPx),
      positiveMod(this.world.position.y, spacingPx),
    );
  }

  private onPointerUp(): void {
    this.isPanning = false;
    this.lastPointer = null;

    if (this.dragTargetUuid) {
      const container = this.symbolContainers.get(this.dragTargetUuid);
      if (container && this.dragMoved) {
        this.sendMove(this.dragTargetUuid, container.position.x, container.position.y);
      }
      this.dragTargetUuid = null;
      this.dragPointerStart = null;
      this.dragSymbolStart = null;
      this.dragMoved = false;
    }
  }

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

  private onKeyDown(ev: KeyboardEvent): void {
    const target = ev.target as HTMLElement | null;
    if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) return;

    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "z") {
      ev.preventDefault();
      if (ev.shiftKey) this.redo();
      else this.undo();
      return;
    }
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "y") {
      ev.preventDefault();
      this.redo();
      return;
    }
    if (ev.key === "Escape") {
      this.wireStart = null;
      this.setToolMode("select");
      return;
    }
    if (!this.selectedUuid || !this.writeAccessValue) return;
    if (this.kindByUuid.get(this.selectedUuid) !== "symbol") {
      if (ev.key === "Delete" || ev.key === "Backspace") this.deleteSelected();
      return;
    }
    switch (ev.key) {
      case "r":
      case "R":
        this.rotateSelected(90);
        break;
      case "x":
      case "X":
        this.mirrorSelected("x");
        break;
      case "y":
      case "Y":
        this.mirrorSelected("y");
        break;
      case "Delete":
      case "Backspace":
        this.deleteSelected();
        break;
    }
  }

  // --- Mutations ---------------------------------------------------------

  private send<P extends object>(action: SchAction, targetUuid: string | undefined, parameters: P): void {
    if (!this.protocol) return;
    this.protocol.send(action, targetUuid, parameters, this.docVersion);
    this.inFlight += 1;
    this.docVersion += 1;
  }

  private sendMove(uuid: string, x: number, y: number): void {
    const params: MoveSymbolParams = { x, y };
    this.send("MOVE_SYMBOL", uuid, params);
  }

  rotateSelected(deltaAngle: number): void {
    if (!this.selectedUuid || this.kindByUuid.get(this.selectedUuid) !== "symbol") return;
    const sym = this.schematic?.symbols?.find((s) => s.uuid === this.selectedUuid);
    if (!sym) return;
    const newAngle = ((sym.angle + deltaAngle) % 360 + 360) % 360;
    const container = this.symbolContainers.get(this.selectedUuid);
    if (container) container.rotation = (newAngle * Math.PI) / 180 * (sym.mirror ? -1 : 1);
    const params: RotateSymbolParams = { angle: newAngle };
    this.send("ROTATE_SYMBOL", this.selectedUuid, params);
  }

  mirrorSelected(axis: "x" | "y"): void {
    if (!this.selectedUuid || this.kindByUuid.get(this.selectedUuid) !== "symbol") return;
    const sym = this.schematic?.symbols?.find((s) => s.uuid === this.selectedUuid);
    if (!sym) return;
    const newAxis = sym.mirror === axis ? "" : axis;
    const params: MirrorSymbolParams = { axis: newAxis };
    this.send("MIRROR_SYMBOL", this.selectedUuid, params);
  }

  createSymbol(symbolId: string, x: number, y: number): void {
    const params: CreateSymbolParams = { symbol_id: symbolId, x, y, unit: 1 };
    this.send("CREATE_SYMBOL", undefined, params);
  }

  createWire(x1: number, y1: number, x2: number, y2: number): void {
    const params: CreateWireParams = { start_x: x1, start_y: y1, end_x: x2, end_y: y2 };
    this.send("CREATE_WIRE", undefined, params);
  }

  createJunction(x: number, y: number): void {
    const params: CreateJunctionParams = { x, y };
    this.send("CREATE_JUNCTION", undefined, params);
  }

  createNoConnect(x: number, y: number): void {
    const params: CreateNoConnectParams = { x, y };
    this.send("CREATE_NO_CONNECT", undefined, params);
  }

  createLabel(text: string, x: number, y: number): void {
    const params: CreateLabelParams = { text, x, y, angle: 0 };
    this.send("CREATE_LABEL", undefined, params);
  }

  editSelectedObject(params: SchEditObjectParams): void {
    if (!this.selectedUuid) return;
    this.send("EDIT_OBJECT", this.selectedUuid, params);
  }

  deleteSelected(): void {
    if (!this.selectedUuid) return;
    this.send("DELETE_OBJECT", this.selectedUuid, {});
    this.selectedUuid = null;
    this.events.emit("selectionChanged", []);
  }

  undo(): void {
    this.send("UNDO", undefined, {});
  }

  redo(): void {
    this.send("REDO", undefined, {});
  }

  getSelectedSymbol(): SchSymbolInstance | undefined {
    if (!this.selectedUuid) return undefined;
    return this.schematic?.symbols?.find((s) => s.uuid === this.selectedUuid);
  }

  /** Discriminated-union selection info, mirroring ../engine.ts's own
   * getSelectedObject -- InspectorPanel-equivalent UI reads this instead of
   * re-deriving kind from a raw uuid. */
  getSelectedInfo():
    | { kind: "symbol"; uuid: string; symbol: SchSymbolInstance }
    | { kind: "wire"; uuid: string }
    | { kind: "junction"; uuid: string }
    | { kind: "no_connect"; uuid: string }
    | { kind: "label"; uuid: string; text: string }
    | null {
    const uuid = this.selectedUuid;
    if (!uuid) return null;
    const kind = this.kindByUuid.get(uuid);
    if (kind === "symbol") {
      const symbol = this.schematic?.symbols?.find((s) => s.uuid === uuid);
      return symbol ? { kind, uuid, symbol } : null;
    }
    if (kind === "label") {
      const label = this.schematic?.labels?.find((l) => l.uuid === uuid);
      return label ? { kind, uuid, text: label.text } : null;
    }
    if (kind === "wire" || kind === "junction" || kind === "no_connect") {
      return { kind, uuid };
    }
    return null;
  }

  get selection(): string[] {
    return this.selectedUuid ? [this.selectedUuid] : [];
  }

  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    this.canvas.removeEventListener("wheel", this.wheelHandler);
    window.removeEventListener("keydown", this.keyHandler);
    this.protocol?.disconnect();
    const teardown = this.ready.then((ok) => {
      if (ok) this.app.destroy();
    });
    canvasLifecycle.set(this.canvas, teardown);
  }
}
