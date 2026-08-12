import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../engine/engine";
import { saveProject, type UploadResponse } from "./api";

export interface SidebarProps {
  engine: PCBViewerEngine | null;
  project: UploadResponse;
}

// Subscribes to engine events; never reads per-frame state (§4.1).
export function Sidebar({ engine, project }: SidebarProps) {
  const [selection, setSelection] = useState<string[]>([]);
  const [writeAccess, setWriteAccess] = useState(project.write_access);
  const [docVersion, setDocVersion] = useState(0);
  const [saveStatus, setSaveStatus] = useState<string | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const unsubs = [
      engine.events.on("selectionChanged", setSelection),
      engine.events.on("leaseChanged", setWriteAccess),
      engine.events.on("docVersionChanged", setDocVersion),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  const handleSave = async () => {
    setSaveStatus("saving...");
    try {
      const result = await saveProject(project.id);
      setSaveStatus(`saved as revision ${result.revision}`);
    } catch (err) {
      setSaveStatus(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <aside className="flex w-64 flex-col gap-4 border-r border-neutral-800 bg-neutral-900 p-4 text-neutral-100">
      <p className="text-sm text-neutral-400">
        {engine ? "Engine ready" : "Connecting..."}
      </p>

      {!writeAccess && (
        <p className="rounded bg-yellow-900/40 px-2 py-1 text-xs text-yellow-300">
          Read-only session
        </p>
      )}

      <div className="text-xs text-neutral-500">doc_version: {docVersion}</div>

      <div className="text-xs text-neutral-500">
        selected: {selection.length > 0 ? selection.join(", ") : "none"}
      </div>

      <div className="flex gap-2">
        <button
          type="button"
          disabled={!engine || !writeAccess}
          onClick={() => engine?.undo()}
          className="rounded bg-neutral-800 px-3 py-1 text-sm disabled:opacity-40"
        >
          Undo
        </button>
        <button
          type="button"
          disabled={!engine || !writeAccess}
          onClick={() => engine?.redo()}
          className="rounded bg-neutral-800 px-3 py-1 text-sm disabled:opacity-40"
        >
          Redo
        </button>
      </div>

      <div className="flex gap-2">
        <button
          type="button"
          title="Shift+R"
          disabled={!engine || !writeAccess || selection.length === 0}
          onClick={() => engine?.rotateSelected(-90)}
          className="rounded bg-neutral-800 px-3 py-1 text-sm disabled:opacity-40"
        >
          Rotate CW
        </button>
        <button
          type="button"
          title="R"
          disabled={!engine || !writeAccess || selection.length === 0}
          onClick={() => engine?.rotateSelected(90)}
          className="rounded bg-neutral-800 px-3 py-1 text-sm disabled:opacity-40"
        >
          Rotate CCW
        </button>
        <button
          type="button"
          title="F"
          disabled={!engine || !writeAccess || selection.length === 0}
          onClick={() => engine?.flipSelected()}
          className="rounded bg-neutral-800 px-3 py-1 text-sm disabled:opacity-40"
        >
          Flip
        </button>
      </div>

      <button
        type="button"
        onClick={handleSave}
        className="rounded bg-blue-700 px-3 py-1 text-sm"
      >
        Save
      </button>
      {saveStatus && <p className="text-xs text-neutral-500">{saveStatus}</p>}
    </aside>
  );
}
