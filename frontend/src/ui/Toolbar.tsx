import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../engine/engine";
import { downloadRevision, saveProject, type UploadResponse } from "./api";
import { FlipIcon, RedoIcon, RotateCcwIcon, RotateCwIcon, SaveIcon, UndoIcon, ZoomFitIcon } from "./icons";

export interface ToolbarProps {
  engine: PCBViewerEngine | null;
  project: UploadResponse;
  /** Returns to the project dashboard (R-ACC-2's project list is now the
   * landing page, not this editor). */
  onExit: () => void;
  /** Switches directly to this same project's schematic view. */
  onOpenSchematic: () => void;
}

interface ToolbarButtonProps {
  title: string;
  disabled?: boolean;
  onClick: () => void;
  children: React.ReactNode;
}

function ToolbarButton({ title, disabled, onClick, children }: ToolbarButtonProps) {
  return (
    <button
      type="button"
      title={title}
      aria-label={title}
      disabled={disabled}
      onClick={onClick}
      className="flex h-8 w-8 items-center justify-center rounded text-neutral-300 hover:bg-neutral-800 hover:text-neutral-100 disabled:pointer-events-none disabled:opacity-30"
    >
      {children}
    </button>
  );
}

function ToolbarDivider() {
  return <div className="mx-1 h-5 w-px bg-neutral-800" />;
}

/**
 * KiCad-style top icon toolbar: the actions a real KiCad session keeps in
 * its own top toolbar (undo/redo, rotate, flip, zoom-to-fit, save), pulled
 * out of the sidebar so the sidebar is free for contextual panels (layers,
 * selection, nets -- see Sidebar.tsx) instead of doubling as an action bar.
 */
export function Toolbar({ engine, project, onExit, onOpenSchematic }: ToolbarProps) {
  const [selection, setSelection] = useState<string[]>([]);
  const [writeAccess, setWriteAccess] = useState(project.write_access);
  const [saveStatus, setSaveStatus] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [lastSavedRevision, setLastSavedRevision] = useState<number | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const unsubs = [
      engine.events.on("selectionChanged", setSelection),
      engine.events.on("leaseChanged", setWriteAccess),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  const handleSave = async () => {
    setSaving(true);
    setSaveStatus("saving...");
    try {
      const result = await saveProject(project.id);
      setSaveStatus(`saved as revision ${result.revision}`);
      setLastSavedRevision(result.revision);
    } catch (err) {
      setSaveStatus(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleDownload = async () => {
    if (lastSavedRevision === null) return;
    try {
      await downloadRevision(project.id, lastSavedRevision);
    } catch (err) {
      setSaveStatus(err instanceof Error ? err.message : String(err));
    }
  };

  const hasSelection = selection.length > 0;

  return (
    <header className="flex h-11 shrink-0 items-center gap-1 border-b border-neutral-800 bg-neutral-900 px-2">
      <button
        type="button"
        title="Back to projects"
        onClick={onExit}
        className="rounded px-2 py-1 text-xs text-neutral-400 hover:bg-neutral-800 hover:text-neutral-100"
      >
        ← Projects
      </button>
      <button
        type="button"
        title="Open this project's schematic"
        onClick={onOpenSchematic}
        className="rounded px-2 py-1 text-xs text-neutral-400 hover:bg-neutral-800 hover:text-neutral-100"
      >
        Schematic
      </button>

      <ToolbarDivider />

      <ToolbarButton title="Undo" disabled={!engine || !writeAccess} onClick={() => engine?.undo()}>
        <UndoIcon />
      </ToolbarButton>
      <ToolbarButton title="Redo" disabled={!engine || !writeAccess} onClick={() => engine?.redo()}>
        <RedoIcon />
      </ToolbarButton>

      <ToolbarDivider />

      <ToolbarButton
        title="Rotate clockwise (Shift+R)"
        disabled={!engine || !writeAccess || !hasSelection}
        onClick={() => engine?.rotateSelected(-90)}
      >
        <RotateCwIcon />
      </ToolbarButton>
      <ToolbarButton
        title="Rotate counter-clockwise (R)"
        disabled={!engine || !writeAccess || !hasSelection}
        onClick={() => engine?.rotateSelected(90)}
      >
        <RotateCcwIcon />
      </ToolbarButton>
      <ToolbarButton
        title="Flip (F)"
        disabled={!engine || !writeAccess || !hasSelection}
        onClick={() => engine?.flipSelected()}
      >
        <FlipIcon />
      </ToolbarButton>

      <ToolbarDivider />

      <ToolbarButton title="Zoom to fit" disabled={!engine} onClick={() => engine?.fitToView()}>
        <ZoomFitIcon />
      </ToolbarButton>

      <div className="flex-1" />

      {!writeAccess && (
        <span className="rounded bg-yellow-900/40 px-2 py-0.5 text-xs text-yellow-300">Read-only</span>
      )}
      {saveStatus && <span className="text-xs text-neutral-500">{saveStatus}</span>}
      <button
        type="button"
        onClick={handleSave}
        disabled={saving}
        className="flex items-center gap-1.5 rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600 disabled:opacity-60"
      >
        <SaveIcon width={14} height={14} />
        Save
      </button>
      {lastSavedRevision !== null && (
        <button
          type="button"
          onClick={handleDownload}
          title={`Download revision ${lastSavedRevision}`}
          className="rounded border border-neutral-700 px-2 py-1.5 text-xs text-neutral-300 hover:bg-neutral-800"
        >
          Download
        </button>
      )}
    </header>
  );
}
