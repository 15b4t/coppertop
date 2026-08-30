import type { PCBViewerEngine } from "../engine/engine";
import { DrcPanel } from "./panels/DrcPanel";
import { FootprintPanel } from "./panels/FootprintPanel";
import { GraphicTextPanel } from "./panels/GraphicTextPanel";
import { InspectorPanel } from "./panels/InspectorPanel";
import { LayersPanel } from "./panels/LayersPanel";
import { NetClassPanel } from "./panels/NetClassPanel";
import { NetsPanel } from "./panels/NetsPanel";
import { RoutingPanel } from "./panels/RoutingPanel";
import { SyncPcbPanel } from "./panels/SyncPcbPanel";
import { ZonePanel } from "./panels/ZonePanel";

export interface SidebarProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

/**
 * A stack of contextual panels (§ui: "room for expansion") rather than the
 * action-button grid it used to be -- Toolbar.tsx now owns undo/redo/
 * rotate/flip/save, freeing the sidebar for the things a real KiCad
 * session keeps in side panels: what's selected, which layers are
 * visible, which nets exist, and (reserved, not yet functional) DRC
 * results. Adding a future panel means adding one more <XPanel /> here,
 * not restructuring the sidebar itself. RoutingPanel/ZonePanel/
 * FootprintPanel/GraphicTextPanel (Phase 2's object lifecycle protocol,
 * architecture Δ1) sit right under the inspector since they're the other
 * half of the same "what am I looking at / what can I do to it" story.
 * NetClassPanel is the odd one out -- projectId, not engine, since it talks
 * to a plain HTTP resource (a project's .kicad_pro) with no relationship to
 * the open WS session at all (see its own doc comment).
 */
export function Sidebar({ engine, projectId }: SidebarProps) {
  return (
    <aside className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-neutral-800 bg-neutral-900 text-neutral-100">
      <InspectorPanel engine={engine} />
      <RoutingPanel engine={engine} />
      <ZonePanel engine={engine} />
      <FootprintPanel engine={engine} />
      <GraphicTextPanel engine={engine} />
      <LayersPanel engine={engine} />
      <NetsPanel engine={engine} />
      <NetClassPanel projectId={projectId} />
      <DrcPanel engine={engine} projectId={projectId} />
      <SyncPcbPanel projectId={projectId} />
    </aside>
  );
}
