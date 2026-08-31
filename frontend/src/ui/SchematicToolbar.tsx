import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../engine/schematic/engine";
import { saveSchematic } from "./api";
import { FlipIcon, RedoIcon, RotateCcwIcon, RotateCwIcon, SaveIcon, UndoIcon, ZoomFitIcon } from "./icons";

export interface SchematicToolbarProps {
  engine: SchematicViewerEngine | null;
  projectId: string;
  onExit: () => void;
  /** Switches directly to this same project's PCB editor, where
   * SyncPcbPanel's "Update PCB from Schematic" lives (see
   * SchematicViewerProps.onOpenPCB's own doc comment). */
  onOpenPCB: () => void;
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

/** Mirrors ../ui/Toolbar.tsx exactly (undo/redo/rotate/mirror/zoom/save),
 * against the schematic engine's own MOVE_SYMBOL/ROTATE_SYMBOL/
 * MIRROR_SYMBOL/UNDO/REDO and its own save endpoint
 * (POST /schematic/save, not the board's /save). */
export function SchematicToolbar({ engine, projectId, onExit, onOpenPCB }: SchematicToolbarProps) {
  const [selection, setSelection] = useState<string[]>([]);
  const [writeAccess, setWriteAccess] = useState(false);
  const [saveStatus, setSaveStatus] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshAccess();
    const unsubs = [engine.events.on("selectionChanged", setSelection), engine.events.on("leaseChanged", setWriteAccess)];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  const handleSave = async () => {
    setSaving(true);
    setSaveStatus("saving...");
    try {
      await saveSchematic(projectId);
      setSaveStatus("saved");
    } catch (err) {
      setSaveStatus(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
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
        title="Open this project's PCB (Update PCB from Schematic lives there)"
        onClick={onOpenPCB}
        className="rounded px-2 py-1 text-xs text-neutral-400 hover:bg-neutral-800 hover:text-neutral-100"
      >
        PCB
      </button>

      <ToolbarDivider />

      <ToolbarButton title="Undo (Ctrl+Z)" disabled={!engine || !writeAccess} onClick={() => engine?.undo()}>
        <UndoIcon />
      </ToolbarButton>
      <ToolbarButton title="Redo (Ctrl+Shift+Z)" disabled={!engine || !writeAccess} onClick={() => engine?.redo()}>
        <RedoIcon />
      </ToolbarButton>

      <ToolbarDivider />

      <ToolbarButton title="Rotate (R)" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.rotateSelected(90)}>
        <RotateCcwIcon />
      </ToolbarButton>
      <ToolbarButton title="Rotate opposite way" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.rotateSelected(-90)}>
        <RotateCwIcon />
      </ToolbarButton>
      <ToolbarButton title="Mirror horizontal (Y)" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.mirrorSelected("y")}>
        <FlipIcon />
      </ToolbarButton>

      <ToolbarDivider />

      <ToolbarButton title="Zoom to fit" disabled={!engine} onClick={() => engine?.fitToView()}>
        <ZoomFitIcon />
      </ToolbarButton>

      <div className="flex-1" />

      {!writeAccess && <span className="rounded bg-yellow-900/40 px-2 py-0.5 text-xs text-yellow-300">Read-only</span>}
      {saveStatus && <span className="text-xs text-neutral-500">{saveStatus}</span>}
      <button
        type="button"
        onClick={handleSave}
        disabled={saving || !writeAccess}
        className="flex items-center gap-1.5 rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600 disabled:opacity-60"
      >
        <SaveIcon width={14} height={14} />
        Save
      </button>
    </header>
  );
}
