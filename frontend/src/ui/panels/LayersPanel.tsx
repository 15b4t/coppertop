import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { REAL_LAYER_ROWS, type RealLayerId } from "../../engine/realLayers";
import type { RatsnestMode } from "../../engine/ratsnest";

export interface LayersPanelProps {
  engine: PCBViewerEngine | null;
}

// NOTE: this flat row list is transitional plumbing only, kept compiling
// against the new real-layer engine API (setRealLayerVisible/
// setMarkersVisible, replacing the old RenderLayerName-keyed
// setLayerVisible) -- the real UI redesign (grouped Copper/Silkscreen/
// Courtyard/Board Outline/Other sections, per realLayers.ts's
// REAL_LAYER_ROWS `group` field) is a separate, later pass. Anchor Markers
// stays its own always-independent toggle, wired to setMarkersVisible --
// see realLayers.ts's own module doc comment for why it isn't a
// RealLayerId.
const RATSNEST_MODES: { mode: RatsnestMode; label: string }[] = [
  { mode: "all", label: "All" },
  { mode: "selected", label: "Selected net" },
  { mode: "off", label: "Off" },
];

export function LayersPanel({ engine }: LayersPanelProps) {
  const [visibility, setVisibility] = useState<Record<RealLayerId, boolean>>(
    () => Object.fromEntries(REAL_LAYER_ROWS.map((l) => [l.id, true])) as Record<RealLayerId, boolean>,
  );
  const [markersVisible, setMarkersVisibleState] = useState(true);
  const [gridVisible, setGridVisibleState] = useState(true);
  const [ratsnestMode, setRatsnestModeState] = useState<RatsnestMode>("all");
  const [incompleteNets, setIncompleteNets] = useState(0);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => setIncompleteNets(engine.getIncompleteRatsnestNetCount());
    refresh();
    return engine.events.on("ratsnestChanged", refresh);
  }, [engine]);

  const toggle = (id: RealLayerId) => {
    const next = !visibility[id];
    setVisibility((v) => ({ ...v, [id]: next }));
    engine?.setRealLayerVisible(id, next);
  };

  const toggleMarkers = () => {
    const next = !markersVisible;
    setMarkersVisibleState(next);
    engine?.setMarkersVisible(next);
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
        {REAL_LAYER_ROWS.map((layer) => (
          <li key={layer.id}>
            <label className="flex h-7 cursor-pointer items-center gap-2 border-b border-app-line-soft px-2.5 text-[12px] text-app-dim">
              <input
                type="checkbox"
                checked={visibility[layer.id]}
                onChange={() => toggle(layer.id)}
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
              checked={markersVisible}
              onChange={toggleMarkers}
              disabled={!engine}
              className="h-3.5 w-3.5 accent-app-accent"
            />
            Anchor Markers
          </label>
        </li>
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
