import type { PCBViewerEngine } from "../engine/engine";
import { FEATURES } from "./features";
import { SidebarTabs } from "./kit";
import { AiAssistantPanel } from "./panels/AiAssistantPanel";
import { DrcPanel } from "./panels/DrcPanel";
import { InspectorPanel } from "./panels/InspectorPanel";

export interface RightSidebarProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

/**
 * The right sidebar: selection-contextual panels -- what's selected, and diagnostics against the
 * board as a whole. Counterpart of Sidebar.tsx's left (structural/
 * browsing) tabs. "Assistant" is a planned-feature preview (no AI backend
 * exists) -- AiAssistantPanel's own doc comment covers why it takes no
 * engine.
 */
export function RightSidebar({ engine, projectId }: RightSidebarProps) {
  return (
    <SidebarTabs
      side="right"
      tabs={[
        { id: "properties", label: "Properties", content: <InspectorPanel engine={engine} /> },
        { id: "drc", label: "DRC", content: <DrcPanel engine={engine} projectId={projectId} /> },
        ...(FEATURES.aiAssistant ? [{ id: "assistant", label: "Assistant", content: <AiAssistantPanel engine={engine} projectId={projectId} /> }] : []),
      ]}
    />
  );
}
