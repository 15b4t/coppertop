import type { PCBViewerEngine } from "../engine/engine";
import { SidebarTabs } from "./kit";
import { DrcPanel } from "./panels/DrcPanel";
import { InspectorPanel } from "./panels/InspectorPanel";

export interface RightSidebarProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

/**
 * The right sidebar: selection-contextual panels (tmp/design/
 * ui_overhaul_plan.md §3) -- what's selected, and diagnostics against the
 * board as a whole. Counterpart of Sidebar.tsx's left (structural/
 * browsing) tabs.
 */
export function RightSidebar({ engine, projectId }: RightSidebarProps) {
  return (
    <SidebarTabs
      side="right"
      tabs={[
        { id: "properties", label: "Properties", content: <InspectorPanel engine={engine} /> },
        { id: "drc", label: "DRC", content: <DrcPanel engine={engine} projectId={projectId} /> },
      ]}
    />
  );
}
