import type { SchematicViewerEngine } from "../engine/schematic/engine";
import { SidebarTabs } from "./kit";
import { SchInspectorPanel } from "./panels/SchInspectorPanel";

export interface SchematicRightSidebarProps {
  engine: SchematicViewerEngine | null;
}

/** Schematic-side counterpart of RightSidebar.tsx: selection-contextual
 * panels. (The assistant is PCB-only in v1: Phase 6 non-goal for schematics.) No DRC-style
 * whole-board diagnostic tab to pair Properties with here -- ERC lives in
 * the left sidebar's "Netlist / ERC" tab instead, since it's a run-once
 * report like netlist generation, not a per-selection panel. */
export function SchematicRightSidebar({ engine }: SchematicRightSidebarProps) {
  return (
    <SidebarTabs
      side="right"
      tabs={[
        { id: "properties", label: "Properties", content: <SchInspectorPanel engine={engine} /> },
      ]}
    />
  );
}
