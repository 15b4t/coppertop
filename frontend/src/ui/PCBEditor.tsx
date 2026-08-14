import { useEffect, useRef, useState } from "react";
import { PCBViewerEngine } from "../engine/engine";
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
}

// React owns the DOM shell; the engine owns the canvas. They communicate
// through the event bus, never through render-loop-coupled props (§4.1).
//
// State, not a ref, holds the engine: mutating a ref schedules no
// re-render, which would leave the sidebar holding `null` forever. The
// cleanup nulls the ref so StrictMode's mount -> unmount -> mount cycle
// never leaves a destroyed engine in scope.
export function PCBEditor({ project, onExit }: PCBEditorProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);

  useEffect(() => {
    if (!canvasRef.current) return undefined;

    const e = new PCBViewerEngine(canvasRef.current);
    e.connect(wsURL(project.id));
    setEngine(e);

    return () => {
      e.destroy();
      setEngine(null);
    };
  }, [project.id]);

  return (
    <div className="flex h-screen w-screen flex-col">
      <Toolbar engine={engine} project={project} onExit={onExit} />
      <div className="flex min-h-0 flex-1">
        <Sidebar engine={engine} projectId={project.id} />
        <main className="relative flex-1">
          <canvas ref={canvasRef} className="h-full w-full" />
          {engine && <StatusBar engine={engine} />}
        </main>
      </div>
    </div>
  );
}
