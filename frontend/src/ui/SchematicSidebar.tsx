import type { SchematicViewerEngine } from "../engine/schematic/engine";
import { SchInspectorPanel } from "./panels/SchInspectorPanel";
import { SchWirePanel } from "./panels/SchWirePanel";
import { SymbolPanel } from "./panels/SymbolPanel";

export interface SchematicSidebarProps {
  engine: SchematicViewerEngine | null;
}

/** Schematic-side counterpart of Sidebar.tsx: selection inspector, then the
 * object-lifecycle tools (draw wire/junction/no-connect/label, place
 * symbol). */
export function SchematicSidebar({ engine }: SchematicSidebarProps) {
  return (
    <aside className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-neutral-800 bg-neutral-900 text-neutral-100">
      <SchInspectorPanel engine={engine} />
      <SchWirePanel engine={engine} />
      <SymbolPanel engine={engine} />
    </aside>
  );
}
