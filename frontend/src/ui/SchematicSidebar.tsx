import type { SchematicViewerEngine } from "../engine/schematic/engine";
import { SidebarTabs } from "./kit";
import { SchNetlistErcPanel } from "./panels/SchNetlistErcPanel";
import { SchWirePanel } from "./panels/SchWirePanel";
import { SymbolPanel } from "./panels/SymbolPanel";

export interface SchematicSidebarProps {
  engine: SchematicViewerEngine | null;
  projectId: string;
}

/** Schematic-side counterpart of Sidebar.tsx (tmp/design/
 * ui_overhaul_plan.md §3): "Tools" groups the object-creation panels (draw
 * wire/junction/no-connect/label, place symbol) the same way the PCB
 * side's Tools tab groups routing/zone/footprint/graphic; "Netlist / ERC"
 * gets its own tab, mirroring the PCB side's Rules/Sync split for
 * cross-cutting, non-drawing actions. */
export function SchematicSidebar({ engine, projectId }: SchematicSidebarProps) {
  return (
    <SidebarTabs
      side="left"
      tabs={[
        {
          id: "tools",
          label: "Tools",
          content: (
            <>
              <SchWirePanel engine={engine} />
              <SymbolPanel engine={engine} />
            </>
          ),
        },
        { id: "netlist", label: "Netlist / ERC", content: <SchNetlistErcPanel engine={engine} projectId={projectId} /> },
      ]}
    />
  );
}
