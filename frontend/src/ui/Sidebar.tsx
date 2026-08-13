import type { PCBViewerEngine } from "../engine/engine";
import { DrcPanel } from "./panels/DrcPanel";
import { InspectorPanel } from "./panels/InspectorPanel";
import { LayersPanel } from "./panels/LayersPanel";
import { NetsPanel } from "./panels/NetsPanel";
import { RoutingPanel } from "./panels/RoutingPanel";

export interface SidebarProps {
  engine: PCBViewerEngine | null;
}

/**
 * A stack of contextual panels (§ui: "room for expansion") rather than the
 * action-button grid it used to be -- Toolbar.tsx now owns undo/redo/
 * rotate/flip/save, freeing the sidebar for the things a real KiCad
 * session keeps in side panels: what's selected, which layers are
 * visible, which nets exist, and (reserved, not yet functional) DRC
 * results. Adding a future panel means adding one more <XPanel /> here,
 * not restructuring the sidebar itself. RoutingPanel (Phase 2's object
 * lifecycle protocol, architecture Δ1) sits right under the inspector
 * since it's the other half of the same "what am I looking at / what can
 * I do to it" story.
 */
export function Sidebar({ engine }: SidebarProps) {
  return (
    <aside className="flex w-72 shrink-0 flex-col overflow-y-auto border-r border-neutral-800 bg-neutral-900 text-neutral-100">
      <InspectorPanel engine={engine} />
      <RoutingPanel engine={engine} />
      <LayersPanel engine={engine} />
      <NetsPanel engine={engine} />
      <DrcPanel />
    </aside>
  );
}
