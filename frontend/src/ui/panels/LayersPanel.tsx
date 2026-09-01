import { useEffect, useState } from "react";
import type { PCBViewerEngine, RenderLayerName } from "../../engine/engine";
import type { RatsnestMode } from "../../engine/ratsnest";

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

const RATSNEST_MODES: { mode: RatsnestMode; label: string }[] = [
  { mode: "all", label: "All" },
  { mode: "selected", label: "Selected net" },
  { mode: "off", label: "Off" },
];

export function LayersPanel({ engine }: LayersPanelProps) {
  const [visibility, setVisibility] = useState<Record<RenderLayerName, boolean>>(
    () => Object.fromEntries(LAYERS.map((l) => [l.name, true])) as Record<RenderLayerName, boolean>,
  );
  const [gridVisible, setGridVisibleState] = useState(true);
  const [ratsnestMode, setRatsnestModeState] = useState<RatsnestMode>("all");
  const [incompleteNets, setIncompleteNets] = useState(0);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => setIncompleteNets(engine.getIncompleteRatsnestNetCount());
    refresh();
    return engine.events.on("ratsnestChanged", refresh);
  }, [engine]);

  const toggle = (name: RenderLayerName) => {
    const next = !visibility[name];
    setVisibility((v) => ({ ...v, [name]: next }));
    engine?.setLayerVisible(name, next);
  };

  const toggleGrid = () => {
    const next = !gridVisible;
    setGridVisibleState(next);
    engine?.setGridVisible(next);
  };

  const setRatsnestMode = (mode: RatsnestMode) => {
    setRatsnestModeState(mode);
    engine?.setRatsnestMode(mode);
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
        <li>
          <label className="flex h-7 cursor-pointer items-center gap-2 border-b border-app-line-soft px-2.5 text-[12px] text-app-dim">
            <input
              type="checkbox"
              checked={gridVisible}
              onChange={toggleGrid}
              disabled={!engine}
              className="h-3.5 w-3.5 accent-app-accent"
            />
            Grid
          </label>
        </li>
      </ul>

      <div className="border-t border-app-line px-2.5 pt-3 pb-3">
        <div className="mb-2 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
          Ratsnest
        </div>
        <div className="flex gap-1">
          {RATSNEST_MODES.map((m) => (
            <button
              key={m.mode}
              type="button"
              disabled={!engine}
              onClick={() => setRatsnestMode(m.mode)}
              className={`flex-1 cursor-pointer px-1.5 py-1 text-[11.5px] disabled:pointer-events-none disabled:opacity-40 ${
                ratsnestMode === m.mode
                  ? "bg-app-accent text-app-panel"
                  : "border border-app-line bg-transparent text-app-text hover:bg-app-hover"
              }`}
            >
              {m.label}
            </button>
          ))}
        </div>
        <div className="mt-2.5 flex items-center justify-between font-mono text-[11px] text-app-dim">
          <span>Incomplete nets</span>
          <span className={incompleteNets > 0 ? "text-warn" : "text-app-faint"}>{incompleteNets}</span>
        </div>
      </div>
    </div>
  );
}
