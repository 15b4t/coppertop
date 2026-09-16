import type { PCBViewerEngine } from "../engine/engine";
import { SidebarTabs } from "./kit";
import { FootprintPanel } from "./panels/FootprintPanel";
import { GraphicTextPanel } from "./panels/GraphicTextPanel";
import { LayersPanel } from "./panels/LayersPanel";
import { NetClassPanel } from "./panels/NetClassPanel";
import { NetsPanel } from "./panels/NetsPanel";
import { RoutingPanel } from "./panels/RoutingPanel";
import { SyncPcbPanel } from "./panels/SyncPcbPanel";
import { ZonePanel } from "./panels/ZonePanel";

export interface SidebarProps {
  engine: PCBViewerEngine | null;
  projectId: string;
  /** Opens the Sync tab instead of the default Layers tab -- see
   * SidebarTabs' own doc comment on defaultTab. */
  defaultTab?: string;
}

/**
 * The left sidebar: structural/browsing panels, reached by tab rather than
 * stacked in one long accordion (SidebarTabs). "Tools" groups the four
 * object-creation panels (Phase 2's object lifecycle protocol) since they're all "arm a
 * canvas gesture" controls, not per-object inspection -- that lives in
 * RightSidebar's Properties tab instead. NetClassPanel/SyncPcbPanel keep
 * taking projectId, not engine, same as before (see their own doc
 * comments) -- this file only changes how a panel is reached, not what it
 * talks to. RoutingPanel now takes both: engine for the tool state itself,
 * projectId so it can fetch the real Default net class
 * (engine.setDefaultNetClass's own doc comment).
 */
export function Sidebar({ engine, projectId, defaultTab }: SidebarProps) {
  return (
    <SidebarTabs
      side="left"
      defaultTab={defaultTab}
      tabs={[
        { id: "layers", label: "Layers", content: <LayersPanel engine={engine} /> },
        { id: "nets", label: "Nets", content: <NetsPanel engine={engine} /> },
        {
          id: "tools",
          label: "Tools",
          content: (
            <>
              <RoutingPanel engine={engine} projectId={projectId} />
              <ZonePanel engine={engine} />
              <FootprintPanel engine={engine} />
              <GraphicTextPanel engine={engine} />
            </>
          ),
        },
        { id: "rules", label: "Rules", content: <NetClassPanel projectId={projectId} /> },
        { id: "sync", label: "Sync", content: <SyncPcbPanel projectId={projectId} /> },
      ]}
    />
  );
}
