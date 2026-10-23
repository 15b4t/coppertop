import { useEffect, useState } from "react";
import type { SchematicViewerEngine, SchToolMode } from "../../engine/schematic/engine";
import { PanelSection } from "./PanelSection";

export interface SchWirePanelProps {
  engine: SchematicViewerEngine | null;
}

const TOOLS: { mode: SchToolMode; label: string; hint: string }[] = [
  { mode: "select", label: "Select", hint: "Click to select, drag to move" },
  { mode: "wire", label: "Draw Wire", hint: "Click to start, click again for each corner; the wire keeps chaining" },
  { mode: "junction", label: "Place Junction", hint: "Click to place" },
  { mode: "no_connect", label: "No-Connect Flag", hint: "Click a dangling pin" },
  { mode: "label", label: "Place Label", hint: "Click, then type the net name" },
];

/**
 * The schematic editor's remaining CREATE_* actions
 * (docs/architecture/schematic-editor.md's "The real action set" section)
 * on top of the canvas (CREATE_WIRE/CREATE_JUNCTION/CREATE_NO_CONNECT/
 * CREATE_LABEL) -- mirrors
 * ../panels/RoutingPanel.tsx's tool-mode button pattern. Symbol placement
 * has its own panel (SymbolPanel.tsx) since it also needs a library
 * search box; these four are simple click-to-place gestures with no
 * per-tool settings.
 */
export function SchWirePanel({ engine }: SchWirePanelProps) {
  const [mode, setMode] = useState<SchToolMode>("select");
  const [writeAccess, setWriteAccess] = useState(false);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = () => setMode(engine.currentToolMode);
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode();
    refreshAccess();
    const unsubs = [engine.events.on("toolModeChanged", setMode), engine.events.on("leaseChanged", setWriteAccess)];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  const disabled = !engine || !writeAccess;

  return (
    <PanelSection title="Draw">
      <div className="flex flex-col gap-1">
        {TOOLS.map((t) => (
          <button
            key={t.mode}
            type="button"
            disabled={disabled}
            title={t.hint}
            onClick={() => engine?.setToolMode(t.mode)}
            className={`cursor-pointer px-2 py-1 text-left text-xs disabled:pointer-events-none disabled:opacity-30 ${
              mode === t.mode ? "bg-app-accent text-app-panel" : "border border-app-line bg-transparent text-app-text hover:bg-app-hover"
            }`}
          >
            {t.label}
          </button>
        ))}
        {mode !== "select" && <p className="text-[11px] text-app-faint">{TOOLS.find((t) => t.mode === mode)?.hint}. Press Esc to finish.</p>}
      </div>
    </PanelSection>
  );
}
