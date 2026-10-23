import { useEffect, useState } from "react";
import type { PCBViewerEngine, ToolMode } from "../../engine/engine";
import { PanelSection } from "./PanelSection";

export interface ZonePanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * CREATE_ZONE (docs/architecture/session-and-protocol.md's "The object
 * lifecycle protocol" section) on top of the canvas: click to place each
 * outline vertex, click near the first vertex (or press Enter) to close
 * and send the polygon -- engine.ts's handleZoneClick/finishZoneDraw own
 * the actual gesture; this panel just holds the fill parameters the next
 * CREATE_ZONE will use, the same "panel drives settings, engine drives the
 * gesture" split RoutingPanel already established.
 *
 * Disclosed gap: an existing zone (this session's or one already in the
 * uploaded file) has no canvas hit-test yet -- see engine.ts's
 * SelectedKind doc comment -- so there is no way to select/edit/delete a
 * zone from here once it's created. Run the DRC panel after drawing a zone
 * near footprints: CREATE_ZONE's fill only clears same-layer vias/traces,
 * not footprint pads yet (backend/internal/session/create_zone.go's own
 * disclosed scope).
 */
export function ZonePanel({ engine }: ZonePanelProps) {
  const [mode, setMode] = useState<ToolMode>("select");
  const [writeAccess, setWriteAccess] = useState(false);
  const [layer, setLayer] = useState<"F.Cu" | "B.Cu">("F.Cu");
  const [net, setNet] = useState(0);
  const [netName, setNetName] = useState("");
  const [nets, setNets] = useState<{ id: number; name: string }[]>([]);
  const [clearance, setClearance] = useState(0.2);
  const [minThickness, setMinThickness] = useState(0.15);
  const [thermalGap, setThermalGap] = useState(0.2);
  const [thermalBridgeWidth, setThermalBridgeWidth] = useState(0.4);
  const [connectPadsSolid, setConnectPadsSolid] = useState(false);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = () => setMode(engine.currentToolMode);
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode();
    refreshAccess();
    const refreshNets = () => {
      const raw = engine.boardMeta?.nets ?? {};
      setNets(
        Object.entries(raw)
          .map(([id, name]) => ({ id: Number(id), name }))
          .filter((n) => n.id !== 0 && n.name)
          .sort((a, b) => a.name.localeCompare(b.name)),
      );
    };
    refreshNets();
    const unsubs = [
      engine.events.on("toolModeChanged", setMode),
      engine.events.on("leaseChanged", setWriteAccess),
      engine.events.on("docVersionChanged", refreshNets),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  useEffect(() => {
    engine?.setZoneDrawSettings({ layer, net, netName, clearance, minThickness, thermalGap, thermalBridgeWidth, connectPadsSolid });
  }, [engine, layer, net, netName, clearance, minThickness, thermalGap, thermalBridgeWidth, connectPadsSolid]);

  const disabled = !engine || !writeAccess;
  const active = mode === "zone";

  return (
    <PanelSection title="Zone Tool">
      <div className="flex flex-col gap-3">
        <button
          type="button"
          disabled={disabled}
          onClick={() => engine?.setToolMode(active ? "select" : "zone")}
          className={`cursor-pointer px-1.5 py-1 text-xs ${
            active ? "bg-app-accent text-app-panel" : "border border-app-line bg-transparent text-app-text hover:bg-app-hover"
          } disabled:pointer-events-none disabled:opacity-30`}
        >
          {active ? "Zone tool on — click to stop" : "Draw Zone"}
        </button>

        <label className="flex items-center justify-between text-xs text-app-dim">
          Layer
          <select
            value={layer}
            disabled={disabled}
            onChange={(e) => setLayer(e.target.value as "F.Cu" | "B.Cu")}
            className="border border-app-line bg-app-sunk px-1.5 py-0.5 font-mono text-app-text disabled:opacity-40"
          >
            <option value="F.Cu">F.Cu</option>
            <option value="B.Cu">B.Cu</option>
          </select>
        </label>
        <label className="flex items-center justify-between gap-2 text-xs text-app-dim">
          Net
          <select
            value={net}
            disabled={disabled}
            onChange={(e) => {
              const id = Number(e.target.value);
              setNet(id);
              setNetName(nets.find((n) => n.id === id)?.name ?? "");
            }}
            className="min-w-0 max-w-[150px] border border-app-line bg-app-sunk px-1.5 py-0.5 font-mono text-app-text disabled:opacity-40"
          >
            <option value={0}>No net</option>
            {nets.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Clearance (mm)
          <input
            type="number"
            step={0.05}
            min={0}
            value={clearance}
            disabled={disabled}
            onChange={(e) => setClearance(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Min thickness (mm)
          <input
            type="number"
            step={0.05}
            min={0.05}
            value={minThickness}
            disabled={disabled}
            onChange={(e) => setMinThickness(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Thermal gap (mm)
          <input
            type="number"
            step={0.05}
            min={0}
            value={thermalGap}
            disabled={disabled}
            onChange={(e) => setThermalGap(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Thermal bridge width (mm)
          <input
            type="number"
            step={0.05}
            min={0.05}
            value={thermalBridgeWidth}
            disabled={disabled}
            onChange={(e) => setThermalBridgeWidth(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center gap-2 text-xs text-app-dim">
          <input
            type="checkbox"
            checked={connectPadsSolid}
            disabled={disabled}
            onChange={(e) => setConnectPadsSolid(e.target.checked)}
            className="accent-app-accent"
          />
          Connect pads solid (no thermal relief)
        </label>

        <p className="text-[11px] text-app-dim">
          Click to place each corner; click the first point again, or press Enter, to close and fill.{" "}
          <span
            className="cursor-help underline decoration-dotted"
            title="Esc cancels. The fill clears same-layer vias and traces but doesn't yet account for footprint pads, so run DRC after drawing a zone near footprints. Existing zones can't be selected or edited from the canvas yet."
          >
            More
          </span>
        </p>
      </div>
    </PanelSection>
  );
}
