import { useCallback, useEffect, useRef, useState } from "react";
import { PCBViewerEngine } from "../engine/engine";
import { Sidebar } from "./Sidebar";
import { StatusBar } from "./StatusBar";
import { Toolbar } from "./Toolbar";
import { UploadForm } from "./UploadForm";
import { uploadBoard, wsURL, type UploadResponse } from "./api";

// React owns the DOM shell; the engine owns the canvas. They communicate
// through the event bus, never through render-loop-coupled props (§4.1).
//
// State, not a ref, holds the engine: mutating a ref schedules no
// re-render, which would leave the sidebar holding `null` forever. The
// cleanup nulls the ref so StrictMode's mount -> unmount -> mount cycle
// never leaves a destroyed engine in scope.
export function PCBEditor() {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);
  const [project, setProject] = useState<UploadResponse | null>(null);
  const [uploadError, setUploadError] = useState<string | null>(null);

  const handleUpload = useCallback(async (file: File) => {
    setUploadError(null);
    try {
      const result = await uploadBoard(file);
      setProject(result);
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    if (!project || !canvasRef.current) return;

    const e = new PCBViewerEngine(canvasRef.current);
    e.connect(wsURL(project.id));
    setEngine(e);

    return () => {
      e.destroy();
      setEngine(null);
    };
  }, [project]);

  if (!project) {
    return <UploadForm onUpload={handleUpload} error={uploadError} />;
  }

  return (
    <div className="flex h-screen w-screen flex-col">
      <Toolbar engine={engine} project={project} />
      <div className="flex min-h-0 flex-1">
        <Sidebar engine={engine} />
        <main className="relative flex-1">
          <canvas ref={canvasRef} className="h-full w-full" />
          {engine && <StatusBar engine={engine} />}
        </main>
      </div>
    </div>
  );
}
