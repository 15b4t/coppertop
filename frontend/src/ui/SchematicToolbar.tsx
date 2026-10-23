import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../engine/schematic/engine";
import { saveSchematic } from "./api";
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

export interface SchematicToolbarProps {
  engine: SchematicViewerEngine | null;
  projectId: string;
  onExit: () => void;
  /** Switches directly to this same project's PCB editor, where
   * SyncPcbPanel's "Update PCB from Schematic" lives (see
   * SchematicViewerProps.onOpenPCB's own doc comment). */
  onOpenPCB: () => void;
  /** Manufacturing is a planned-feature preview (see ManufacturingScreen's
   * own doc comment) -- reachable from here the same way PCB is. */
  onOpenManufacturing: () => void;
  onOpenSettings: () => void;
  onOpenPalette: () => void;
  /** Opens the import screen (QA-7) -- mirrors ../ui/Toolbar.tsx's own. */
  onOpenImport: () => void;
}

/** Mirrors ../ui/Toolbar.tsx exactly (undo/redo/rotate/mirror/zoom/save),
 * against the schematic engine's own MOVE_SYMBOL/ROTATE_SYMBOL/
 * MIRROR_SYMBOL/UNDO/REDO and its own save endpoint
 * (POST /schematic/save, not the board's /save). */
export function SchematicToolbar({
  engine,
  projectId,
  onExit,
  onOpenPCB,
  onOpenManufacturing,
  onOpenSettings,
  onOpenPalette,
  onOpenImport,
}: SchematicToolbarProps) {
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
    <header className="flex h-9 shrink-0 items-center gap-1.5 border-b border-app-line bg-app-toolbar px-2">
      <Button size="sm" title="Back to projects" onClick={onExit}>
        ← Projects
      </Button>
      <Button size="sm" title="Open this project's PCB (Update PCB from Schematic lives there)" onClick={onOpenPCB}>
        PCB
      </Button>
      <Button size="sm" title="Manufacturing (preview -- not built yet)" onClick={onOpenManufacturing}>
        Manufacturing
      </Button>
      <Button size="sm" title="Import another design as a new project" onClick={onOpenImport}>
        Import
      </Button>

      <Divider />

      <IconButton title="Undo (Ctrl+Z)" disabled={!engine || !writeAccess} onClick={() => engine?.undo()}>
        <UndoIcon width={13} height={13} />
      </IconButton>
      <IconButton title="Redo (Ctrl+Shift+Z)" disabled={!engine || !writeAccess} onClick={() => engine?.redo()}>
        <RedoIcon width={13} height={13} />
      </IconButton>

      <Divider />

      <IconButton title="Rotate (R)" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.rotateSelected(90)}>
        <RotateCcwIcon width={13} height={13} />
      </IconButton>
      <IconButton title="Rotate opposite way" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.rotateSelected(-90)}>
        <RotateCwIcon width={13} height={13} />
      </IconButton>
      <IconButton title="Mirror horizontal (Y)" disabled={!engine || !writeAccess || !hasSelection} onClick={() => engine?.mirrorSelected("y")}>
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
      <Button variant="solid" size="sm" onClick={() => void handleSave()} disabled={saving || !writeAccess}>
        <SaveIcon width={13} height={13} />
        Save
      </Button>
    </header>
  );
}
