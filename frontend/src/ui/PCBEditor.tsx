import { useEffect, useRef, useState } from "react";
import { PCBViewerEngine } from "../engine/engine";
import { RightSidebar } from "./RightSidebar";
import { Sidebar } from "./Sidebar";
import { StatusBar } from "./StatusBar";
import { Toolbar } from "./Toolbar";
import { Button } from "./kit";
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
  /** Opens the import screen (QA-7, Toolbar's "Import" button). */
  onOpenImport: () => void;
  /** Lets App.tsx's Command Palette drive Undo/Redo without lifting the
   * whole engine lifecycle up -- App only ever calls engine?.undo()/redo()
   * on the value handed back here, mirroring what Toolbar already does
   * with its own local `engine` prop. */
  onEngineReady?: (engine: PCBViewerEngine | null) => void;
}

// React owns the DOM shell; the engine owns the canvas. They communicate
// through the event bus, never through render-loop-coupled props.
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
  onOpenImport,
  onEngineReady,
}: PCBEditorProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);
  const [footprintCount, setFootprintCount] = useState<number | null>(null);
  const [dismissedForProject, setDismissedForProject] = useState<string | null>(null);
  const [syncJump, setSyncJump] = useState(0);
  const bannerDismissed = dismissedForProject === project.id;

  // QA-3: a project created schematic-first still gets a blank PCB (every
  // project has one), but nothing here previously told the user that
  // Sidebar's Sync tab -- SyncPcbPanel's "Update PCB from Schematic",
  // already fully functional -- is how to populate it; the schematic side
  // already prompts explicitly when it's the empty one (SchematicViewer's
  // "This project has no schematic yet" screen). footprintCount === 0 after
  // a real BOARD_LOAD is the same signal as an empty schematic, just
  // reached from boardMeta instead of a hasSchematic flag, since a PCB
  // never has a "doesn't exist yet" state the way a schematic does.
  useEffect(() => {
    if (!engine) return undefined;
    // "Nothing on the board" -- not just zero parsed footprints: a legacy
    // board whose parts use a node shape this parser doesn't read as
    // footprints still has real traces/zones/outline, and telling its owner
    // to sync parts in would be wrong.
    const refresh = () => {
      const meta = engine.boardMeta;
      setFootprintCount(
        meta
          ? meta.footprints.length +
              meta.trace_uuids.length +
              meta.via_uuids.length +
              meta.zones.length +
              meta.board_texts.length
          : null,
      );
    };
    refresh();
    return engine.events.on("docVersionChanged", refresh);
  }, [engine]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return undefined;

    const canvas = document.createElement("canvas");
    canvas.className = "h-full w-full cursor-crosshair";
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
        onOpenImport={onOpenImport}
      />
      <div className="flex min-h-0 flex-1">
        <Sidebar key={syncJump} engine={engine} projectId={project.id} defaultTab={syncJump > 0 ? "sync" : undefined} />
        {/* bg matches engine/theme.ts's fixed canvas background (0x001023, same
            in both chrome themes) -- a safety fill for any sliver uncovered
            before the PixiJS canvas element is sized, rather than falling
            back to the browser's white default. */}
        <main ref={containerRef} className="relative flex-1 bg-[#001023]">
          {footprintCount === 0 && project.write_access && !bannerDismissed && (
            <div className="absolute top-0 right-0 left-0 z-10 flex items-center justify-between gap-3 border-b border-app-line bg-app-panel px-3 py-1.5 text-xs">
              <span>This board has no footprints yet. If this project has a schematic, use Sync to bring its parts in.</span>
              <div className="flex shrink-0 items-center gap-2.5">
                <Button size="sm" variant="solid" onClick={() => setSyncJump((n) => n + 1)}>
                  Open Sync tab
                </Button>
                <button
                  type="button"
                  onClick={() => setDismissedForProject(project.id)}
                  className="cursor-pointer px-1 text-app-dim hover:text-app-text"
                >
                  Dismiss
                </button>
              </div>
            </div>
          )}
          {engine && <StatusBar engine={engine} />}
        </main>
        <RightSidebar engine={engine} projectId={project.id} />
      </div>
    </div>
  );
}
