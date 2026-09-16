import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { REAL_LAYER_ROWS, type RealLayerId } from "../../engine/realLayers";
import type { RatsnestMode } from "../../engine/ratsnest";

export interface LayersPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * Real per-KiCad-layer visibility toggles (realLayers.ts's RealLayerId/
 * REAL_LAYER_ROWS), grouped the way real KiCad's own Layers tab groups
 * them -- one row per real layer, not a layer×type matrix. What's real
 * here: F.Cu/B.Cu, F.SilkS/B.SilkS, F.CrtYd/B.CrtYd, Edge.Cuts, and an
 * "Other Text" catch-all for board-level User/Dwgs/Cmts/Eco text. Hiding a
 * row also makes its objects unselectable (engine.ts's real-layer hit-test
 * gating) -- visibility gates selection, a locked product decision, not a
 * KiCad-style "active layer" concept.
 *
 * Deliberately excluded, disclosed, not an oversight: F.Mask/B.Mask/
 * F.Paste/B.Paste/F.Fab/B.Fab, and User/Dwgs/Cmts/Eco *shape* primitives
 * (gr_line/rect/circle, as opposed to text) -- there is no extraction
 * pipeline for either anywhere in this codebase (see realLayers.ts's own
 * module doc comment). No per-inner-copper-layer split either (OQ-5: any
 * inner/through-hole object is gated by the F.Cu/B.Cu toggles together,
 * under an "either" rule, not a dedicated third toggle). No real per-board
 * layer-stack read -- this row list is fixed, matching this pass's fixed
 * extraction scope, not derived from the board's own actual layer stack
 * (an existing, disclosed Phase 2 gap, unaffected by this pass).
 *
 * Today's independent Traces/Vias/Copper-Arcs/Zones toggles (this panel's
 * pre-2026-09-17 shape) are gone -- folded entirely into the per-real-layer
 * toggles above, a real, disclosed capability loss: hiding F.Cu now hides
 * its traces+vias+pads+zones together, with no way to hide just one of
 * those while keeping the others on any more (that's the job of a real
 * KiCad "Objects" tab, out of scope here). Anchor Markers stays its own
 * separate, always-independent toggle regardless -- confirmed engine-only
 * debug aid, not a real KiCad layer.
 */
function groupedLayerRows(): { group: string; rows: typeof REAL_LAYER_ROWS }[] {
  const order: string[] = [];
  const byGroup = new Map<string, typeof REAL_LAYER_ROWS>();
  for (const row of REAL_LAYER_ROWS) {
    let rows = byGroup.get(row.group);
    if (!rows) {
      rows = [];
      byGroup.set(row.group, rows);
      order.push(row.group);
    }
    rows.push(row);
  }
  return order.map((group) => ({ group, rows: byGroup.get(group)! }));
}

// Computed once at module load -- REAL_LAYER_ROWS is a fixed constant, not
// per-board data, so this never needs to be recomputed per render.
const GROUPED_LAYER_ROWS = groupedLayerRows();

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
      {GROUPED_LAYER_ROWS.map(({ group, rows }) => (
        <ul key={group}>
          <li className="px-2.5 pt-2 pb-0.5 font-heading text-[9.5px] font-semibold tracking-[.09em] text-app-faint uppercase">
            {group}
          </li>
          {rows.map((layer) => (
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
        </ul>
      ))}
      <ul>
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
