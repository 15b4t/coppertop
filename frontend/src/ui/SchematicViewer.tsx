import { useEffect, useRef, useState } from "react";
import { SchematicViewerEngine } from "../engine/schematic/engine";
import { SchematicRightSidebar } from "./SchematicRightSidebar";
import { SchematicSidebar } from "./SchematicSidebar";
import { SchematicToolbar } from "./SchematicToolbar";
import {
  createBlankSchematic,
  generateSchematicFromPCB,
  getSchematic,
  schWsURL,
  uploadSchematic,
  wrongKicadFileKind,
  UnauthorizedError,
  type SchGenReport,
  type UploadResponse,
} from "./api";
import { Button, PromptModal } from "./kit";
import { showError } from "./toast";
import { SchStatusBar } from "./SchStatusBar";

export interface SchematicViewerProps {
  /** The PCB project this schematic belongs to -- a schematic is a second,
   * independent file on the same project (schematic.go's own doc comment),
   * not a separate project of its own. */
  project: UploadResponse;
  onExit: () => void;
  /** Switches directly to this same project's PCB editor -- SyncPcbPanel's
   * "Update PCB from Schematic" panel already fully implements S3-1's
   * "syncs it to a new PCB" exit criterion (docs/history/plan/phase_03.md), but it
   * lives in the PCB editor's own sidebar with no link to it from here, so
   * a schematic-first user had no discoverable way to reach it (they'd
   * have to already know to go back to the dashboard and open the PCB side
   * separately). */
  onOpenPCB: () => void;
  onOpenManufacturing: () => void;
  onOpenSettings: () => void;
  onOpenPalette: () => void;
  /** Opens the import screen (QA-7) -- mirrors PCBEditorProps.onOpenImport. */
  onOpenImport: () => void;
  onUnauthorized: () => void;
  /** Lets App.tsx's Command Palette drive Undo/Redo without lifting the
   * whole engine lifecycle up -- mirrors PCBEditorProps.onEngineReady. */
  onEngineReady?: (engine: SchematicViewerEngine | null) => void;
}

/**
 * Phase 3 slice 2: the live schematic editor.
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
export function SchematicViewer({
  project,
  onExit,
  onOpenPCB,
  onOpenManufacturing,
  onOpenSettings,
  onOpenPalette,
  onOpenImport,
  onUnauthorized,
  onEngineReady,
}: SchematicViewerProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [engine, setEngine] = useState<SchematicViewerEngine | null>(null);
  const [hasSchematic, setHasSchematic] = useState<boolean | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  // Survives the reloadNonce bump into the live editor below (unlike an
  // upload/generate failure, which is toasted and only makes sense in the
  // pre-load empty state) -- the resolved/generic split is exactly the
  // kind of thing a user should see prominently once landing in the
  // result, not something buried in a response they never look at.
  const [generationReport, setGenerationReport] = useState<SchGenReport | null>(null);
  // Bumped after a successful upload to re-run the fetch effect below.
  const [reloadNonce, setReloadNonce] = useState(0);
  const [labelRequest, setLabelRequest] = useState<{ x: number; y: number } | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    return engine.events.on("labelTextRequested", setLabelRequest);
  }, [engine]);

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
          canvas.className = "h-full w-full cursor-crosshair";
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
          onEngineReady?.(e);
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
      if (engineRef) {
        engineRef.destroy();
        onEngineReady?.(null);
      }
      if (canvasEl && container) container.removeChild(canvasEl);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- onUnauthorized/onEngineReady are stable callbacks from App.tsx
  }, [project.id, reloadNonce]);

  const handleUpload = async (file: File) => {
    const wrongKind = await wrongKicadFileKind(file, "kicad_sch");
    if (wrongKind) {
      showError(wrongKind);
      return;
    }
    setUploading(true);
    try {
      await uploadSchematic(project.id, file);
      setReloadNonce((n) => n + 1);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  const handleCreateBlank = async () => {
    setUploading(true);
    try {
      await createBlankSchematic(project.id);
      setReloadNonce((n) => n + 1);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  const handleGenerateFromPCB = async () => {
    setUploading(true);
    try {
      const result = await generateSchematicFromPCB(project.id);
      setGenerationReport(result.report);
      setReloadNonce((n) => n + 1);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      {hasSchematic ? (
        <SchematicToolbar
          engine={engine}
          projectId={project.id}
          onExit={onExit}
          onOpenPCB={onOpenPCB}
          onOpenManufacturing={onOpenManufacturing}
          onOpenSettings={onOpenSettings}
          onOpenPalette={onOpenPalette}
          onOpenImport={onOpenImport}
        />
      ) : (
        <header className="flex h-9 shrink-0 items-center justify-between border-b border-app-line bg-app-toolbar px-3">
          <div className="flex items-center gap-3">
            <button type="button" onClick={onExit} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
              ← Projects
            </button>
            <span className="font-heading text-[10.5px] font-semibold tracking-[.16em] text-app-dim uppercase">Schematic</span>
          </div>
          <div className="flex items-center gap-3">
            <button type="button" onClick={onOpenPCB} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
              PCB
            </button>
            <button type="button" onClick={onOpenImport} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
              Import
            </button>
          </div>
        </header>
      )}

      <div className="flex min-h-0 flex-1">
        {hasSchematic && <SchematicSidebar engine={engine} projectId={project.id} />}
        {/* bg matches engine/schematic/theme.ts's fixed canvas background
            (0xf5f4ef -- eeschema's light paper look, unlike the PCB side's
            dark navy) -- a safety fill for any sliver uncovered before the
            PixiJS canvas element is sized. */}
        <main ref={containerRef} className={`relative flex-1 text-app-text ${hasSchematic ? "bg-[#f5f4ef]" : "bg-app-bg"}`}>
          {hasSchematic && generationReport && (
            <div className="absolute top-0 right-0 left-0 z-10 flex items-center justify-between gap-3 border-b border-app-line bg-app-panel px-3 py-1.5 text-xs">
              <span>
                Drafted from your PCB: <strong>{generationReport.resolved_count}</strong> parts matched a library symbol and{" "}
                <strong>{generationReport.generic_count}</strong> use a generic &ldquo;?&rdquo; symbol you should review. {generationReport.nets_wired}{" "}
                nets were wired. This is a starting point, not a finished schematic &mdash; rearrange and correct as needed.
              </span>
              <button
                type="button"
                onClick={() => setGenerationReport(null)}
                className="cursor-pointer px-1 text-app-dim hover:text-app-text"
              >
                Dismiss
              </button>
            </div>
          )}
          {hasSchematic && !engine && <p className="p-4 text-sm text-app-dim">Connecting...</p>}

          {loadError && <p className="p-4 text-sm text-err">{loadError}</p>}

          {hasSchematic === false && (
            <div className="flex h-full flex-col items-center justify-center gap-3">
              <p className="text-sm text-app-dim">This project has no schematic yet.</p>
              <div className="flex items-center gap-3">
                <label className="inline-flex h-[31px] cursor-pointer items-center border border-app-accent bg-app-accent px-3.5 font-heading text-[13.5px] font-semibold text-app-panel">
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
                <span className="text-xs text-app-faint">or</span>
                <Button
                  size="lg"
                  disabled={uploading}
                  onClick={() => void handleGenerateFromPCB()}
                  title="Places a symbol for every real footprint already on this project's PCB, wired by net -- a draft to review, not a hand-authored schematic"
                >
                  {uploading ? "Working..." : "Generate from PCB"}
                </Button>
                <span className="text-xs text-app-faint">or</span>
                <Button size="lg" disabled={uploading} onClick={() => void handleCreateBlank()}>
                  {uploading ? "Working..." : "New blank schematic"}
                </Button>
              </div>
            </div>
          )}

          {hasSchematic === null && !loadError && <p className="p-4 text-sm text-app-dim">Loading...</p>}
          {engine && hasSchematic && <SchStatusBar engine={engine} />}
        </main>
        {hasSchematic && <SchematicRightSidebar engine={engine} />}
      </div>
      {labelRequest && engine && (
        <PromptModal
          title="Place label"
          label="Label text"
          confirmLabel="Place"
          onSubmit={(text) => {
            engine.createLabel(text, labelRequest.x, labelRequest.y);
            setLabelRequest(null);
          }}
          onCancel={() => setLabelRequest(null)}
        />
      )}
    </div>
  );
}
