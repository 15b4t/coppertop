import { useEffect, useRef, useState } from "react";
import { PCBViewerEngine } from "../engine/engine";
import { RightSidebar } from "./RightSidebar";
import { Sidebar } from "./Sidebar";
import { StatusBar } from "./StatusBar";
import { Toolbar } from "./Toolbar";
import { wsURL, type UploadResponse } from "./api";

export interface PCBEditorProps {
  /** The already-created project to open -- ProjectDashboard is now
   * responsible for getting here (upload/open/duplicate all produce an
   * UploadResponse-shaped project), so this component no longer owns its
   * own upload flow. */
  project: UploadResponse;
  /** Returns to the project dashboard, e.g. via Toolbar's "Projects"
   * button. */
  onExit: () => void;
  /** Switches directly to this same project's schematic view (Toolbar's
   * "Schematic" button) -- without this, the only way to reach a project's
   * schematic from here was back out to the dashboard and find its
   * "Schematic" button again, which buried "Update PCB from Schematic"
   * (SyncPcbPanel, already fully functional) behind a detour a user
   * wouldn't necessarily know to take. */
  onOpenSchematic: () => void;
  onOpenManufacturing: () => void;
  onOpenSettings: () => void;
  onOpenPalette: () => void;
  /** Lets App.tsx's Command Palette drive Undo/Redo without lifting the
   * whole engine lifecycle up -- App only ever calls engine?.undo()/redo()
   * on the value handed back here, mirroring what Toolbar already does
   * with its own local `engine` prop. */
  onEngineReady?: (engine: PCBViewerEngine | null) => void;
}

// React owns the DOM shell; the engine owns the canvas. They communicate
// through the event bus, never through render-loop-coupled props (§4.1).
//
// State, not a ref, holds the engine: mutating a ref schedules no
// re-render, which would leave the sidebar holding `null` forever. The
// cleanup nulls the ref so StrictMode's mount -> unmount -> mount cycle
// never leaves a destroyed engine in scope.
//
// The <canvas> itself is created imperatively inside the effect, one fresh
// element per engine instance, instead of being a single JSX node reused
// across remounts. This isn't a style choice: PixiJS's Application.init()
// hangs forever -- no error, no rejection, verified in isolation with no
// app code involved at all -- if a new Application is init()'d on a
// <canvas> that a previous, now-destroyed Application already ran on.
// React 18 StrictMode's dev-mode mount -> cleanup -> mount cycle does
// exactly that to a single JSX-rendered <canvas> (the DOM node survives
// the synthetic unmount; only the effect re-runs), which is why the editor
// silently never finished connecting -- app.init() for the second,
// surviving engine never resolved, so connect() never got past its own
// `this.ready` gate. Giving each mount its own canvas element sidesteps
// the reinit-on-the-same-canvas case entirely, whatever its root cause
// turns out to be inside PixiJS/the browser's WebGL implementation.
export function PCBEditor({
  project,
  onExit,
  onOpenSchematic,
  onOpenManufacturing,
  onOpenSettings,
  onOpenPalette,
  onEngineReady,
}: PCBEditorProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return undefined;

    const canvas = document.createElement("canvas");
    canvas.className = "h-full w-full";
    container.appendChild(canvas);

    const e = new PCBViewerEngine(canvas);
    e.connect(wsURL(project.id));
    setEngine(e);
    onEngineReady?.(e);

    return () => {
      e.destroy();
      setEngine(null);
      onEngineReady?.(null);
      container.removeChild(canvas);
    };
    // onEngineReady is App.tsx's setPcbEngine, a stable useState setter.
  }, [project.id, onEngineReady]);

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <Toolbar
        engine={engine}
        project={project}
        onExit={onExit}
        onOpenSchematic={onOpenSchematic}
        onOpenManufacturing={onOpenManufacturing}
        onOpenSettings={onOpenSettings}
        onOpenPalette={onOpenPalette}
      />
      <div className="flex min-h-0 flex-1">
        <Sidebar engine={engine} projectId={project.id} />
        {/* bg matches engine/theme.ts's fixed canvas background (0x001023, same
            in both chrome themes) -- a safety fill for any sliver uncovered
            before the PixiJS canvas element is sized, rather than falling
            back to the browser's white default. */}
        <main ref={containerRef} className="relative flex-1 bg-[#001023]">
          {engine && <StatusBar engine={engine} />}
        </main>
        <RightSidebar engine={engine} projectId={project.id} />
      </div>
    </div>
  );
}
