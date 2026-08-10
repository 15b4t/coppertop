import { Application } from "pixi.js";

export type ConnectionState = "disconnected" | "connecting" | "connected";

export interface EngineEvents {
  selectionChanged: string[];
  docVersionChanged: number;
  connectionStateChanged: ConnectionState;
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

// PCBViewerEngine owns the canvas and the PixiJS render loop. It is PURE
// TypeScript: no React import, ever. React may call its imperative methods
// but must never re-render as a consequence of a frame tick (§4.1).
//
// Bake/lift/hittest/zone/WS-protocol handling are not yet implemented; see
// the sibling modules in this directory.
export class PCBViewerEngine {
  readonly events = new EngineEventBus();
  private readonly app: Application;
  private destroyed = false;

  constructor(canvas: HTMLCanvasElement) {
    this.app = new Application();
    void this.app
      .init({ canvas, resizeTo: canvas.parentElement ?? window, antialias: true })
      .catch((err: unknown) => {
        console.error("PCBViewerEngine: PixiJS init failed", err);
      });
  }

  connect(url: string): void {
    this.events.emit("connectionStateChanged", "connecting");
    void url; // WS handshake and BOARD_LOAD ingestion: not yet implemented.
  }

  // Idempotent: safe under React StrictMode's mount -> unmount -> mount.
  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    this.app.destroy(true);
  }
}
