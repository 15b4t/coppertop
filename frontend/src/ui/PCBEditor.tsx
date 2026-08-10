import { useEffect, useRef, useState } from "react";
import { PCBViewerEngine } from "../engine/engine";
import { Sidebar } from "./Sidebar";
import { StatusBar } from "./StatusBar";

export interface PCBEditorProps {
  projectId: string;
}

// React owns the DOM shell; the engine owns the canvas. They communicate
// through the event bus, never through render-loop-coupled props (§4.1).
//
// State, not a ref, holds the engine: mutating a ref schedules no
// re-render, which would leave the sidebar holding `null` forever. The
// cleanup nulls the ref so StrictMode's mount -> unmount -> mount cycle
// never leaves a destroyed engine in scope.
export function PCBEditor({ projectId }: PCBEditorProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);

  useEffect(() => {
    if (!canvasRef.current) return;

    const e = new PCBViewerEngine(canvasRef.current);
    e.connect(`/ws/projects/${projectId}`);
    setEngine(e);

    return () => {
      e.destroy();
      setEngine(null);
    };
  }, [projectId]);

  return (
    <div className="flex h-screen w-screen">
      <Sidebar engine={engine} />
      <main className="relative flex-1">
        <canvas ref={canvasRef} className="h-full w-full" />
        {engine && <StatusBar engine={engine} />}
      </main>
    </div>
  );
}
