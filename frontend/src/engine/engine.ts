import { Application, Container, FederatedPointerEvent } from "pixi.js";
import { ProtocolClient, type DecodedBuffer } from "./protocol";
import { bakeFootprintMarkers, bakeTraces, bakeVias, parseTraces, parseVias } from "./bake";
import { SpatialGrid, type HitTestEntry } from "./hittest";
import { DragSession } from "./lift";
import type { BoardLoadMeta, ControlFrame, FootprintMeta } from "../shared/protocol";

export type ConnectionState = "disconnected" | "connecting" | "connected";

export interface EngineEvents {
  selectionChanged: string[];
  docVersionChanged: number;
  connectionStateChanged: ConnectionState;
  leaseChanged: boolean;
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
 * - No pan/zoom camera yet -- the board is drawn 1 world unit = 1 px in a
 *   single static container.
 * - No real per-footprint hit-test bbox (backend/internal/view doesn't
 *   compute one yet); a fixed-radius circle around each footprint's
 *   position stands in.
 * - A PATCH/ACK triggers a full re-bake rather than re-baking only the
 *   moved footprint (§4.2's steady-state contract is about what's baked,
 *   not how incrementally; correctness holds, efficiency doesn't yet).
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

  private selectedUuid: string | null = null;
  private writeAccess = false;
  private docVersion = 0;

  constructor(canvas: HTMLCanvasElement) {
    this.app = new Application();
    this.world = new Container();
    void this.app
      .init({ canvas, resizeTo: canvas.parentElement ?? window, antialias: true })
      .then(() => {
        this.app.stage.addChild(this.world);
        this.app.stage.eventMode = "static";
        this.app.stage.hitArea = this.app.screen;
        this.app.stage.on("pointerdown", (ev: FederatedPointerEvent) => this.onPointerDown(ev));
      })
      .catch((err: unknown) => {
        console.error("PCBViewerEngine: PixiJS init failed", err);
      });
  }

  connect(url: string): void {
    this.protocol = new ProtocolClient({
      onConnectionStateChanged: (state) => this.events.emit("connectionStateChanged", state),
      onBoardLoadMeta: (meta) => this.handleBoardLoadMeta(meta),
      onBuffer: (buf) => this.pendingBuffers.set(buf.bufferId, buf),
      onBoardLoadEnd: (docVersion) => this.handleBoardLoadEnd(docVersion),
      onControlFrame: (frame) => this.handleControlFrame(frame),
    });
    this.protocol.connect(url);
  }

  private handleBoardLoadMeta(meta: BoardLoadMeta): void {
    this.meta = meta;
    this.writeAccess = meta.write_access;
    this.events.emit("leaseChanged", meta.write_access);
    this.pendingBuffers.clear();
  }

  private handleBoardLoadEnd(docVersion: number): void {
    this.docVersion = docVersion;
    this.events.emit("docVersionChanged", docVersion);
    this.rebake();
  }

  private handleControlFrame(frame: ControlFrame): void {
    switch (frame.type) {
      case "ACK":
        this.docVersion = frame.doc_version;
        this.events.emit("docVersionChanged", frame.doc_version);
        break;
      case "PATCH":
        this.docVersion = frame.doc_version;
        this.applyPatchToLocalMeta(frame.target_uuid, frame.parameters);
        this.events.emit("docVersionChanged", frame.doc_version);
        this.rebake();
        break;
      case "NACK":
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

  private applyPatchToLocalMeta(targetUuid: string, parameters: unknown): void {
    if (!this.meta) return;
    const fp = this.meta.footprints.find((f) => f.uuid === targetUuid);
    if (!fp) return;
    const p = parameters as { x?: number; y?: number; angle?: number };
    if (p.x !== undefined && p.y !== undefined) {
      fp.pos = [p.x, p.y, fp.pos[2]];
    } else if (p.angle !== undefined) {
      fp.pos = [fp.pos[0], fp.pos[1], p.angle];
    }
  }

  private roleBufferId(role: "traces" | "vias"): number | undefined {
    return this.meta?.buffers.find((b) => b.role === role)?.id;
  }

  private rebake(): void {
    if (!this.meta) return;
    this.world.removeChildren();

    const tracesId = this.roleBufferId("traces");
    const viasId = this.roleBufferId("vias");
    const tracesBuf = tracesId !== undefined ? this.pendingBuffers.get(tracesId) : undefined;
    const viasBuf = viasId !== undefined ? this.pendingBuffers.get(viasId) : undefined;

    if (tracesBuf) this.world.addChild(bakeTraces(parseTraces(tracesBuf)));
    if (viasBuf) this.world.addChild(bakeVias(parseVias(viasBuf)));
    this.world.addChild(bakeFootprintMarkers(this.meta.footprints));

    this.hitGrid = buildHitGrid(this.meta.footprints);
    this.fitToView();
  }

  /**
   * Scales and centers the world container so the baked geometry fills
   * the canvas. Without this, 1 board mm = 1 px with no camera at all, so
   * a real board (tens to hundreds of mm) renders as a speck in the
   * corner of the canvas -- this was caught from an actual screenshot,
   * not assumed. This is a one-shot fit, not a real pan/zoom camera
   * (still a tracked gap -- no user-driven pan/zoom exists yet).
   */
  private fitToView(): void {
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
  }

  /** Sends one MOVE_COMPONENT for the current selection (§6.5: one
   * mutation per gesture). snapEnabled matches the modifier-key contract
   * in §4.4. */
  moveSelected(dx: number, dy: number, snapEnabled = true): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    const { x, y } = this.dragSession.computePosition(
      { x: fp.pos[0], y: fp.pos[1] },
      { x: dx, y: dy },
      snapEnabled,
    );
    this.protocol.send("MOVE_COMPONENT", this.selectedUuid, { x, y }, this.docVersion);
  }

  rotateSelected(deltaAngle: number, snapEnabled = true): void {
    if (!this.selectedUuid || !this.meta || !this.protocol || !this.writeAccess) return;
    const fp = this.meta.footprints.find((f) => f.uuid === this.selectedUuid);
    if (!fp) return;
    const angle = this.dragSession.computeAngle(fp.pos[2], deltaAngle, snapEnabled);
    this.protocol.send("ROTATE_COMPONENT", this.selectedUuid, { angle }, this.docVersion);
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

  // Idempotent: safe under React StrictMode's mount -> unmount -> mount.
  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    this.protocol?.disconnect();
    this.app.destroy(true);
  }
}

function buildHitGrid(footprints: FootprintMeta[]): SpatialGrid {
  const radius = 1; // mm; stand-in until real bboxes exist (see class doc).
  const entries: HitTestEntry[] = footprints.map((fp, i) => ({
    uuid: fp.uuid,
    bbox: {
      minX: fp.pos[0] - radius,
      minY: fp.pos[1] - radius,
      maxX: fp.pos[0] + radius,
      maxY: fp.pos[1] + radius,
    },
    layerOrder: fp.flipped ? 0 : i,
  }));
  return new SpatialGrid(entries);
}
