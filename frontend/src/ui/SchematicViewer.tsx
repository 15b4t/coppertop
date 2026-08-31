import { useEffect, useRef, useState } from "react";
import { SchematicViewerEngine } from "../engine/schematic/engine";
import { SchematicSidebar } from "./SchematicSidebar";
import { SchematicToolbar } from "./SchematicToolbar";
import { createBlankSchematic, getSchematic, schWsURL, uploadSchematic, UnauthorizedError, type UploadResponse } from "./api";

export interface SchematicViewerProps {
  /** The PCB project this schematic belongs to -- a schematic is a second,
   * independent file on the same project (schematic.go's own doc comment),
   * not a separate project of its own. */
  project: UploadResponse;
  onExit: () => void;
  /** Switches directly to this same project's PCB editor -- SyncPcbPanel's
   * "Update PCB from Schematic" panel already fully implements S3-1's
   * "syncs it to a new PCB" exit criterion (docs/plan/phase_03.md), but it
   * lives in the PCB editor's own sidebar with no link to it from here, so
   * a schematic-first user had no discoverable way to reach it (they'd
   * have to already know to go back to the dashboard and open the PCB side
   * separately). */
  onOpenPCB: () => void;
  onUnauthorized: () => void;
}

/**
 * Phase 3 slice 2 (tmp/phase-3/ROADMAP.md): the live schematic editor.
 * Slice 1's plain-HTTP getSchematic() is still used for the initial
 * "does this project even have a schematic yet" check (a project with none
 * shows the upload prompt below, exactly as before) -- but once one
 * exists, this component opens the schematic's own WS session
 * (ws.SchematicRouter, an independent write-lease/undo-history/session
 * from the board's) instead of calling engine.load() with a one-shot
 * fetch, so CREATE_SYMBOL/CREATE_WIRE/MOVE_SYMBOL/etc. actually reach the
 * server.
 *
 * Exactly ONE `<main ref={containerRef}>` exists across every render of
 * this component -- an earlier draft returned two entirely different JSX
 * trees (one before hasSchematic resolved, a second with Toolbar/Sidebar
 * once it did), each with its own `<main ref={containerRef}>` element.
 * containerRef.current is captured *synchronously* at the top of the
 * effect below, before the async getSchematic() call resolves; by the
 * time it resolved and tried to append the canvas, React had already
 * swapped in the second branch's own, different `<main>` element, so the
 * canvas was appended to an already-detached DOM node -- present in memory,
 * invisible on screen, no console error (caught by real browser
 * verification, not code-reading: canvas never appeared after uploading a
 * schematic). Keeping one stable layout with conditionally-rendered
 * *content* inside it, not conditionally-rendered *layouts*, is the fix.
 */
export function SchematicViewer({ project, onExit, onOpenPCB, onUnauthorized }: SchematicViewerProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [engine, setEngine] = useState<SchematicViewerEngine | null>(null);
  const [hasSchematic, setHasSchematic] = useState<boolean | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  // Bumped after a successful upload to re-run the fetch effect below.
  const [reloadNonce, setReloadNonce] = useState(0);

  useEffect(() => {
    // Same cancelled/engineRef/canvasEl discipline Slice 1 established --
    // see this file's git history for why a cleanup returned from inside
    // the async IIFE doesn't register with React at all.
    let cancelled = false;
    let engineRef: SchematicViewerEngine | null = null;
    let canvasEl: HTMLCanvasElement | null = null;
    const container = containerRef.current;

    // eslint-disable-next-line react-hooks/set-state-in-effect -- resetting for a fresh project.id/reloadNonce
    setLoadError(null);
    setHasSchematic(null);
    setEngine(null);

    void (async () => {
      try {
        const resp = await getSchematic(project.id);
        if (cancelled) return;
        setHasSchematic(resp.has_schematic);
        if (resp.has_schematic && container) {
          const canvas = document.createElement("canvas");
          canvas.className = "h-full w-full";
          container.appendChild(canvas);
          canvasEl = canvas;
          const e = new SchematicViewerEngine(canvas);
          engineRef = e;
          if (cancelled) {
            e.destroy();
            container.removeChild(canvas);
            return;
          }
          setEngine(e);
          e.connect(schWsURL(project.id));
        }
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          onUnauthorized();
          return;
        }
        if (!cancelled) setLoadError(err instanceof Error ? err.message : String(err));
      }
    })();

    return () => {
      cancelled = true;
      if (engineRef) engineRef.destroy();
      if (canvasEl && container) container.removeChild(canvasEl);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- onUnauthorized is a stable callback from App.tsx
  }, [project.id, reloadNonce]);

  const handleUpload = async (file: File) => {
    setUploadError(null);
    setUploading(true);
    try {
      await uploadSchematic(project.id, file);
      setReloadNonce((n) => n + 1);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setUploadError(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  const handleCreateBlank = async () => {
    setUploadError(null);
    setUploading(true);
    try {
      await createBlankSchematic(project.id);
      setReloadNonce((n) => n + 1);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setUploadError(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col">
      {hasSchematic ? (
        <SchematicToolbar engine={engine} projectId={project.id} onExit={onExit} onOpenPCB={onOpenPCB} />
      ) : (
        <header className="flex h-12 shrink-0 items-center justify-between border-b border-neutral-800 bg-neutral-950 px-4 text-neutral-100">
          <h1 className="text-sm font-semibold tracking-wide text-neutral-300 uppercase">Schematic</h1>
          <div className="flex items-center gap-3">
            <button type="button" onClick={onOpenPCB} className="text-xs text-neutral-500 hover:text-neutral-300">
              Open PCB
            </button>
            <button type="button" onClick={onExit} className="text-xs text-neutral-500 hover:text-neutral-300">
              Back to projects
            </button>
          </div>
        </header>
      )}

      <div className="flex min-h-0 flex-1">
        {hasSchematic && <SchematicSidebar engine={engine} projectId={project.id} />}
        <main ref={containerRef} className="relative flex-1 bg-neutral-950 text-neutral-100">
          {hasSchematic && !engine && <p className="p-4 text-sm text-neutral-500">Connecting...</p>}

          {loadError && <p className="p-4 text-sm text-red-400">{loadError}</p>}

          {hasSchematic === false && (
            <div className="flex h-full flex-col items-center justify-center gap-3">
              <p className="text-sm text-neutral-400">This project has no schematic yet.</p>
              <div className="flex items-center gap-3">
                <label className="flex cursor-pointer items-center gap-2 rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600">
                  {uploading ? "Working..." : "Upload a .kicad_sch file"}
                  <input
                    type="file"
                    accept=".kicad_sch"
                    disabled={uploading}
                    className="hidden"
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      if (file) void handleUpload(file);
                    }}
                  />
                </label>
                <span className="text-xs text-neutral-500">or</span>
                <button
                  type="button"
                  disabled={uploading}
                  onClick={() => void handleCreateBlank()}
                  className="rounded bg-neutral-700 px-3 py-1.5 text-sm font-medium text-neutral-100 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-50"
                >
                  {uploading ? "Working..." : "New blank schematic"}
                </button>
              </div>
              {uploadError && <span className="text-xs text-red-400">{uploadError}</span>}
            </div>
          )}

          {hasSchematic === null && !loadError && <p className="p-4 text-sm text-neutral-500">Loading...</p>}
        </main>
      </div>
    </div>
  );
}
