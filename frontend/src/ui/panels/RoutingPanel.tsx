import { useEffect, useState } from "react";
import type { PCBViewerEngine, ToolMode } from "../../engine/engine";
import { getNetClasses } from "../api";
import { PanelSection } from "./PanelSection";

export interface RoutingPanelProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

const TOOLS: { mode: ToolMode; label: string }[] = [
  { mode: "select", label: "Select" },
  { mode: "trace", label: "Draw Trace" },
  { mode: "via", label: "Place Via" },
];

/**
 * Phase 2's object lifecycle protocol
 * (docs/architecture/session-and-protocol.md's "The object lifecycle
 * protocol" section) on top of the
 * canvas: switches which gesture the engine's pointer handlers interpret
 * (select / draw a trace / place a via), and holds the width/layer/via
 * size/drill the NEXT CREATE_TRACE/CREATE_VIA will use. Tool state itself
 * lives in the engine (React calls imperative methods, never owns
 * per-gesture state) -- this panel just reflects it and drives it.
 */
export function RoutingPanel({ engine, projectId }: RoutingPanelProps) {
  const [mode, setMode] = useState<ToolMode>("select");
  const [width, setWidth] = useState(0.25);
  const [layer, setLayer] = useState<"F.Cu" | "B.Cu">("F.Cu");
  const [viaSize, setViaSize] = useState(0.6);
  const [viaDrill, setViaDrill] = useState(0.3);
  const [writeAccess, setWriteAccess] = useState(false);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = () => setMode(engine.currentToolMode);
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode();
    refreshAccess();
    const unsubs = [
      engine.events.on("toolModeChanged", setMode),
      engine.events.on("leaseChanged", setWriteAccess),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  useEffect(() => {
    engine?.setRoutingSettings({ width, layer, viaSize, viaDrill });
  }, [engine, width, layer, viaSize, viaDrill]);

  // A trace/via that inherits a real net via snapping (engine.ts's
  // resolveSnap) uses this project's real Default net class's
  // track-width/via-size/clearance instead of the manual fields above --
  // see engine.ts's DefaultNetClassValues doc comment for why only the
  // Default class, not full pattern-based per-net-class resolution.
  // clearance additionally gates the live-clearance check (clearanceCheck.ts)
  // entirely: while this fetch hasn't resolved yet (or the project has no
  // Default class), that check simply never runs, rather than falling back
  // to any hardcoded number. Fetched once per project, same call
  // NetClassPanel already uses (getNetClasses) -- a failed fetch (e.g. no
  // .kicad_pro yet) just leaves the engine's own null default in place.
  useEffect(() => {
    if (!engine) return;
    let cancelled = false;
    getNetClasses(projectId)
      .then((res) => {
        if (cancelled) return;
        const def = res.classes.find((c) => c.name === "Default");
        engine.setDefaultNetClass(
          def
            ? {
                trackWidth: def.track_width,
                viaDiameter: def.via_diameter,
                viaDrill: def.via_drill,
                clearance: def.clearance,
              }
            : null,
        );
      })
      .catch(() => {
        if (!cancelled) engine.setDefaultNetClass(null);
      });
    return () => {
      cancelled = true;
    };
  }, [engine, projectId]);

  const disabled = !engine || !writeAccess;

  return (
    <PanelSection title="Routing Tools">
      <div className="flex flex-col gap-3">
        <div className="flex gap-1">
          {TOOLS.map((t) => (
            <button
              key={t.mode}
              type="button"
              disabled={disabled}
              onClick={() => engine?.setToolMode(t.mode)}
              className={`flex-1 cursor-pointer px-1.5 py-1 text-xs ${
                mode === t.mode
                  ? "bg-app-accent text-app-panel"
                  : "border border-app-line bg-transparent text-app-text hover:bg-app-hover"
              } disabled:pointer-events-none disabled:opacity-30`}
            >
              {t.label}
            </button>
          ))}
        </div>

        <label className="flex items-center justify-between text-xs text-app-dim">
          Trace width (mm)
          <input
            type="number"
            step={0.05}
            min={0.05}
            value={width}
            disabled={disabled}
            onChange={(e) => setWidth(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Trace layer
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
        <label className="flex items-center justify-between text-xs text-app-dim">
          Via size (mm)
          <input
            type="number"
            step={0.05}
            min={0.1}
            value={viaSize}
            disabled={disabled}
            onChange={(e) => setViaSize(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>
        <label className="flex items-center justify-between text-xs text-app-dim">
          Via drill (mm)
          <input
            type="number"
            step={0.05}
            min={0.05}
            value={viaDrill}
            disabled={disabled}
            onChange={(e) => setViaDrill(Number(e.target.value))}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
          />
        </label>

        <p className="text-[11px] text-app-dim">
          {mode === "trace"
            ? "Press and drag from where the trace starts to where it ends, then release. Ends on a pad or track connect to it."
            : mode === "via"
              ? "Click to place a via. Clicking on a pad or track connects it to that net."
              : "Pick a tool, or select an object on the canvas."}{" "}
          <span
            className="cursor-help underline decoration-dotted"
            title="Esc cancels and returns to Select. Delete/Backspace removes the selected object. A trace or via that isn't started or ended on a pad or track is created unconnected, using the width/via size above."
          >
            More
          </span>
        </p>
      </div>
    </PanelSection>
  );
}
