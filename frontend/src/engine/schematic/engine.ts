import { Application, Container, FederatedPointerEvent, Graphics } from "pixi.js";
import type { Schematic } from "../../ui/api";
import { bakeJunctions, bakeNoConnects, bakeSheets, bakeSymbolInstance, bakeWires, makeFreeText, makeLabelText } from "./bake";
import { SCH_THEME } from "./theme";

// Same StrictMode-safe canvas/Application lifecycle pattern as
// ../engine.ts's PCBViewerEngine (see its own constructor/destroy doc
// comments for the full "why" -- PixiJS's app.init() hangs forever if a
// new Application is init()'d on a canvas a previous, now-destroyed
// Application already ran on). A separate WeakMap, not a shared one: each
// canvas element is only ever used by one engine anyway, so there is no
// cross-engine coordination to lose by keeping this independent -- doing
// so also avoids importing anything from engine.ts, keeping this a
// genuinely separate, simpler surface per tmp/phase-3/ROADMAP.md.
const canvasLifecycle = new WeakMap<HTMLCanvasElement, Promise<void>>();

/**
 * Read-only schematic viewer: parses nothing itself (that's the backend's
 * job, internal/schview) -- just bakes an already-fetched Schematic view
 * model into world-space PixiJS objects and provides pan/zoom. No drag, no
 * hit-test, no selection, no undo/redo, no WS protocol (Phase 3 slice 1,
 * tmp/phase-3/ROADMAP.md). One Container+Graphics per placed symbol
 * instance is deliberate here, not a violation of ../engine.ts's "one
 * Graphics per layer" rule -- that rule exists for the PCB engine's
 * steady-state performance budget at up to ~1,500 footprints with
 * per-frame drag re-bake; this engine is read-only, and the schematic
 * NFR target (200 symbols, ≤1.0s open) has no per-frame budget to protect.
 */
export class SchematicViewerEngine {
  private readonly app: Application;
  private readonly world: Container;
  private readonly canvas: HTMLCanvasElement;
  private readonly ready: Promise<boolean>;
  private destroyed = false;
  private cameraInitialized = false;

  private isPanning = false;
  private lastPointer: { x: number; y: number } | null = null;
  private readonly wheelHandler = (ev: WheelEvent) => this.onWheel(ev);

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
        this.app.stage.addChild(this.world);
        this.app.stage.eventMode = "static";
        this.app.stage.hitArea = this.app.screen;
        this.app.stage.on("pointerdown", (ev: FederatedPointerEvent) => this.onPointerDown(ev));
        this.app.stage.on("pointermove", (ev: FederatedPointerEvent) => this.onPointerMove(ev));
        this.app.stage.on("pointerup", () => this.onPointerUp());
        this.app.stage.on("pointerupoutside", () => this.onPointerUp());
        // Native listener, not a Pixi FederatedWheelEvent -- matches
        // PCBViewerEngine's own onWheel exactly (../engine.ts): the only
        // reliable way to preventDefault() page scroll, and clientX/clientY
        // + getBoundingClientRect() is the proven zoom-to-cursor math
        // reused below rather than reinvented.
        canvas.addEventListener("wheel", this.wheelHandler, { passive: false });
        return true;
      })
      .catch((err: unknown) => {
        console.error("SchematicViewerEngine: PixiJS init failed", err);
        return false;
      });
  }

  /** Bakes `sch` into the world container, replacing anything previously
   * loaded, and fits the camera to it on first load only (a later reload
   * of the same schematic -- there is no live-update path in this slice,
   * but a caller could still call load() again -- shouldn't fight a user's
   * existing pan/zoom, same rule ../engine.ts's fitToView already follows
   * for BOARD_LOAD). */
  async load(sch: Schematic): Promise<void> {
    const ok = await this.ready;
    if (!ok || this.destroyed) return;

    this.world.removeChildren();

    const lines = new Graphics();
    bakeWires(lines, sch.wires);
    bakeJunctions(lines, sch.junctions);
    bakeNoConnects(lines, sch.no_connects);
    bakeSheets(lines, sch.sheets);
    this.world.addChild(lines);

    for (const sym of sch.symbols ?? []) {
      const def = sch.symbol_defs?.[sym.lib_id];
      // No definition resolves for this lib_id: schview.Extract's own
      // UnresolvedLibIDs already flags this server-side as a real,
      // disclosed gap. Skipping the symbol here (rather than drawing a
      // placeholder shape) keeps that gap visible instead of papering
      // over it with an invented shape.
      if (def) this.world.addChild(bakeSymbolInstance(sym, def));
    }
    for (const l of sch.labels ?? []) this.world.addChild(makeLabelText(l));
    for (const t of sch.texts ?? []) this.world.addChild(makeFreeText(t));

    if (!this.cameraInitialized) {
      this.fitToView();
      this.cameraInitialized = true;
    }
  }

  private fitToView(): void {
    // Defensive: force app.screen to match the real container size before
    // reading it. Not the cause of a real bug found during this slice's
    // browser verification (that turned out to be SchematicViewer.tsx's
    // own DOM structure missing PCBEditor.tsx's `min-h-0` flex wrapper --
    // fixed there instead, see SchematicViewer.tsx's comment), but resizeTo
    // still resolves via a ResizeObserver that isn't guaranteed to have
    // fired by the time load() runs right after app.init(), unlike
    // PCBViewerEngine's fitToView which only ever runs after a full
    // BOARD_LOAD round trip. Cheap and correct to assert either way.
    const parent = this.canvas.parentElement;
    if (parent && (parent.clientWidth !== this.app.screen.width || parent.clientHeight !== this.app.screen.height)) {
      this.app.renderer.resize(parent.clientWidth, parent.clientHeight);
    }
    const bounds = this.world.getLocalBounds();
    const screen = this.app.screen;
    if (screen.width <= 0 || screen.height <= 0 || bounds.width <= 0 || bounds.height <= 0) return;
    const margin = 0.9;
    const scale = Math.min((screen.width * margin) / bounds.width, (screen.height * margin) / bounds.height);
    this.world.scale.set(scale);
    this.world.position.set(
      screen.width / 2 - (bounds.x + bounds.width / 2) * scale,
      screen.height / 2 - (bounds.y + bounds.height / 2) * scale,
    );
  }

  private onPointerDown(ev: FederatedPointerEvent): void {
    this.isPanning = true;
    this.lastPointer = { x: ev.global.x, y: ev.global.y };
  }

  private onPointerMove(ev: FederatedPointerEvent): void {
    if (!this.isPanning || !this.lastPointer) return;
    const dx = ev.global.x - this.lastPointer.x;
    const dy = ev.global.y - this.lastPointer.y;
    this.world.position.x += dx;
    this.world.position.y += dy;
    this.lastPointer = { x: ev.global.x, y: ev.global.y };
  }

  private onPointerUp(): void {
    this.isPanning = false;
    this.lastPointer = null;
  }

  /** Zoom-to-cursor, same math as PCBViewerEngine.onWheel (../engine.ts):
   * capture the world point under the cursor, rescale, then shift position
   * so that same world point is still under the cursor afterward. */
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

  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    this.canvas.removeEventListener("wheel", this.wheelHandler);
    const teardown = this.ready.then((ok) => {
      if (ok) this.app.destroy();
    });
    canvasLifecycle.set(this.canvas, teardown);
  }
}
