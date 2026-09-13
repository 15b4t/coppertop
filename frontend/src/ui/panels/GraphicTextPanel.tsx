import { useEffect, useState } from "react";
import type { PCBViewerEngine, ToolMode } from "../../engine/engine";
import { PanelSection } from "./PanelSection";

export interface GraphicTextPanelProps {
  engine: PCBViewerEngine | null;
}

const TOOLS: { mode: ToolMode; label: string }[] = [
  { mode: "graphic", label: "Draw Outline" },
  { mode: "text", label: "Place Text" },
];

/**
 * CREATE_GRAPHIC (board outline, Edge.Cuts) and CREATE_TEXT (board-level
 * text, e.g. a silkscreen label) share one panel since both are "board
 * annotation" tools rather than routing/placement -- see
 * docs/architecture/session-and-protocol.md's "The object lifecycle
 * protocol" section.
 * Outline lines are Edge.Cuts-only and straight-segment-only: see
 * engine.ts's beginGraphicDraw for why the layer isn't a user choice here
 * (the server's "graphics" render buffer only ever populates from
 * Edge.Cuts), and curved corners (gr_arc) are a disclosed gap -- a board
 * outline with rounded corners can't be fully represented by this tool yet.
 */
export function GraphicTextPanel({ engine }: GraphicTextPanelProps) {
  const [mode, setMode] = useState<ToolMode>("select");
  const [writeAccess, setWriteAccess] = useState(false);
  const [graphicWidth, setGraphicWidth] = useState(0.15);
  const [text, setText] = useState("TEXT");
  const [textLayer, setTextLayer] = useState<"F.SilkS" | "B.SilkS">("F.SilkS");
  const [height, setHeight] = useState(1);
  const [thickness, setThickness] = useState(0.15);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = () => setMode(engine.currentToolMode);
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode();
    refreshAccess();
    const unsubs = [engine.events.on("toolModeChanged", setMode), engine.events.on("leaseChanged", setWriteAccess)];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  useEffect(() => {
    engine?.setGraphicDrawSettings({ width: graphicWidth });
  }, [engine, graphicWidth]);

  useEffect(() => {
    engine?.setTextPlaceSettings({ text, layer: textLayer, height, thickness });
  }, [engine, text, textLayer, height, thickness]);

  const disabled = !engine || !writeAccess;

  return (
    <PanelSection title="Outline & Text" badge="Phase 2">
      <div className="flex flex-col gap-3">
        <div className="flex gap-1">
          {TOOLS.map((t) => (
            <button
              key={t.mode}
              type="button"
              disabled={disabled}
              onClick={() => engine?.setToolMode(mode === t.mode ? "select" : t.mode)}
              className={`flex-1 cursor-pointer px-1.5 py-1 text-xs ${
                mode === t.mode ? "bg-app-accent text-app-panel" : "border border-app-line bg-transparent text-app-text hover:bg-app-hover"
              } disabled:pointer-events-none disabled:opacity-30`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {mode === "graphic" && (
          <label className="flex items-center justify-between text-xs text-app-dim">
            Line width (mm)
            <input
              type="number"
              step={0.05}
              min={0.05}
              value={graphicWidth}
              disabled={disabled}
              onChange={(e) => setGraphicWidth(Number(e.target.value))}
              className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
            />
          </label>
        )}

        {mode === "text" && (
          <>
            <label className="flex items-center justify-between text-xs text-app-dim">
              Text
              <input
                type="text"
                value={text}
                disabled={disabled}
                onChange={(e) => setText(e.target.value)}
                className="w-28 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
              />
            </label>
            <label className="flex items-center justify-between text-xs text-app-dim">
              Layer
              <select
                value={textLayer}
                disabled={disabled}
                onChange={(e) => setTextLayer(e.target.value as "F.SilkS" | "B.SilkS")}
                className="border border-app-line bg-app-sunk px-1.5 py-0.5 font-mono text-app-text disabled:opacity-40"
              >
                <option value="F.SilkS">F.SilkS</option>
                <option value="B.SilkS">B.SilkS</option>
              </select>
            </label>
            <label className="flex items-center justify-between text-xs text-app-dim">
              Height (mm)
              <input
                type="number"
                step={0.1}
                min={0.1}
                value={height}
                disabled={disabled}
                onChange={(e) => setHeight(Number(e.target.value))}
                className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
              />
            </label>
            <label className="flex items-center justify-between text-xs text-app-dim">
              Thickness (mm)
              <input
                type="number"
                step={0.05}
                min={0.05}
                value={thickness}
                disabled={disabled}
                onChange={(e) => setThickness(Number(e.target.value))}
                className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
              />
            </label>
          </>
        )}

        <p className="text-[11px] text-app-faint">
          Outline lines are drawn on Edge.Cuts, straight segments only (no curved corners yet). Text places at a
          single click. Esc cancels and returns to Select.
        </p>
      </div>
    </PanelSection>
  );
}
