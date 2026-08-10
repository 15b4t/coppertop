import type { PCBViewerEngine } from "../engine/engine";

export interface SidebarProps {
  engine: PCBViewerEngine | null;
}

// Subscribes to engine events; never reads per-frame state (§4.1).
export function Sidebar({ engine }: SidebarProps) {
  return (
    <aside className="w-64 border-r border-neutral-800 bg-neutral-900 p-4 text-neutral-100">
      <p className="text-sm text-neutral-400">
        {engine ? "Engine ready" : "Connecting..."}
      </p>
    </aside>
  );
}
