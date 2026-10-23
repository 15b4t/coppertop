import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../engine/engine";
import { downloadRevision, saveProject, type UploadResponse } from "./api";
import {
  FlipIcon,
  RedoIcon,
  RotateCcwIcon,
  RotateCwIcon,
  SaveIcon,
  SearchIcon,
  SettingsIcon,
  UndoIcon,
  ZoomFitIcon,
} from "./icons";
import { Button, Divider, IconButton, Tag } from "./kit";

export interface ToolbarProps {
  engine: PCBViewerEngine | null;
  project: UploadResponse;
  /** Returns to the project dashboard (R-ACC-2's project list is now the
   * landing page, not this editor). */
  onExit: () => void;
  /** Switches directly to this same project's schematic view. */
  onOpenSchematic: () => void;
  /** Manufacturing is a planned-feature preview (see ManufacturingScreen's
   * own doc comment) -- reachable from here the same way Schematic is. */
  onOpenManufacturing: () => void;
  onOpenSettings: () => void;
  onOpenPalette: () => void;
  /** Opens the import screen (QA-7) -- previously only reachable from the
   * dashboard, so importing a second design meant leaving whatever project
   * you had open first. Cancelling there returns here, to this project. */
  onOpenImport: () => void;
}

/**
 * KiCad-style top icon toolbar: the actions a real KiCad session keeps in
 * its own top toolbar (undo/redo, rotate, flip, zoom-to-fit, save), pulled
 * out of the sidebar so the sidebar is free for contextual panels (layers,
 * selection, nets -- see Sidebar.tsx) instead of doubling as an action bar.
 */
export function Toolbar({
  engine,
  project,
  onExit,
  onOpenSchematic,
  onOpenManufacturing,
  onOpenSettings,
  onOpenPalette,
  onOpenImport,
}: ToolbarProps) {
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
    <header className="flex h-9 shrink-0 items-center gap-1.5 border-b border-app-line bg-app-toolbar px-2">
      <Button size="sm" title="Back to projects" onClick={onExit}>
        ← Projects
      </Button>
      <Button size="sm" title="Open this project's schematic" onClick={onOpenSchematic}>
        Schematic
      </Button>
      <Button size="sm" title="Manufacturing export & pre-flight checks" onClick={onOpenManufacturing}>
        Manufacturing
      </Button>
      <Button size="sm" title="Import another design as a new project" onClick={onOpenImport}>
        Import
      </Button>

      <Divider />

      <IconButton title="Undo" disabled={!engine || !writeAccess} onClick={() => engine?.undo()}>
        <UndoIcon width={13} height={13} />
      </IconButton>
      <IconButton title="Redo" disabled={!engine || !writeAccess} onClick={() => engine?.redo()}>
        <RedoIcon width={13} height={13} />
      </IconButton>

      <Divider />

      <IconButton
        title="Rotate clockwise (Shift+R)"
        disabled={!engine || !writeAccess || !hasSelection}
        onClick={() => engine?.rotateSelected(-90)}
      >
        <RotateCwIcon width={15} height={15} />
      </IconButton>
      <IconButton
        title="Rotate counter-clockwise (R)"
        disabled={!engine || !writeAccess || !hasSelection}
        onClick={() => engine?.rotateSelected(90)}
      >
        <RotateCcwIcon width={15} height={15} />
      </IconButton>
      <IconButton title="Flip (F)" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.flipSelected()}>
        <FlipIcon width={13} height={13} />
      </IconButton>

      <Divider />

      <IconButton title="Zoom to fit" disabled={!engine} onClick={() => engine?.fitToView()}>
        <ZoomFitIcon width={13} height={13} />
      </IconButton>

      <div className="flex-1" />

      <Button size="sm" title="Search or run a command (⌘K)" onClick={onOpenPalette}>
        <SearchIcon width={12} height={12} />
        Command palette
      </Button>
      <IconButton title="Settings (theme, shortcuts)" onClick={onOpenSettings}>
        <SettingsIcon width={13} height={13} />
      </IconButton>

      <Divider />

      {!writeAccess && <Tag tone="warn">Read-only</Tag>}
      {saveStatus && <span className="font-mono text-[10.5px] text-app-faint">{saveStatus}</span>}
      <Button variant="solid" size="sm" onClick={() => void handleSave()} disabled={saving}>
        <SaveIcon width={13} height={13} />
        Save
      </Button>
      {lastSavedRevision !== null && (
        <Button size="sm" onClick={() => void handleDownload()} title={`Download revision ${lastSavedRevision}`}>
          Download
        </Button>
      )}
    </header>
  );
}
