import { useState } from "react";
import type { PCBViewerEngine, RenderLayerName } from "../../engine/engine";

export interface LayersPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * Visibility toggles for the engine's own render groups. NOT a 1:1 map of
 * KiCad's actual per-file layers (F.Cu/B.Cu/F.SilkS/... all still bake
 * together within "Footprints" -- see RenderLayerName's doc comment in
 * engine.ts) -- labeled honestly here rather than implying a fidelity the
 * renderer doesn't have yet. Lives directly in the sidebar's "Layers" tab
 * (Sidebar.tsx) -- no PanelSection wrapper, since the tab itself is the
 * section label.
 */
const LAYERS: { name: RenderLayerName; label: string }[] = [
  { name: "outline", label: "Board Outline" },
  { name: "zones", label: "Zones" },
  { name: "traces", label: "Traces" },
  { name: "vias", label: "Vias" },
  { name: "arcs", label: "Copper Arcs" },
  { name: "footprints", label: "Footprints (Pads + Silk)" },
  { name: "courtyard", label: "Courtyard Outlines" },
  { name: "markers", label: "Anchor Markers" },
];

export function LayersPanel({ engine }: LayersPanelProps) {
  const [visibility, setVisibility] = useState<Record<RenderLayerName, boolean>>(
    () => Object.fromEntries(LAYERS.map((l) => [l.name, true])) as Record<RenderLayerName, boolean>,
  );

  const toggle = (name: RenderLayerName) => {
    const next = !visibility[name];
    setVisibility((v) => ({ ...v, [name]: next }));
    engine?.setLayerVisible(name, next);
  };

  return (
    <div>
      <div className="px-2.5 pt-2.5 pb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
        Layer stack
      </div>
      <ul>
        {LAYERS.map((layer) => (
          <li key={layer.name}>
            <label className="flex h-7 cursor-pointer items-center gap-2 border-b border-app-line-soft px-2.5 text-[12px] text-app-dim">
              <input
                type="checkbox"
                checked={visibility[layer.name]}
                onChange={() => toggle(layer.name)}
                disabled={!engine}
                className="h-3.5 w-3.5 accent-app-accent"
              />
              {layer.label}
            </label>
          </li>
        ))}
      </ul>
    </div>
  );
}
