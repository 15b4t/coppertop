import { useEffect, useState } from "react";
import type { SchematicViewerEngine, SchToolMode } from "../../engine/schematic/engine";
import { searchSymbols, type SymbolSearchResult } from "../api";
import { PanelSection } from "./PanelSection";

export interface SymbolPanelProps {
  engine: SchematicViewerEngine | null;
}

/**
 * CREATE_SYMBOL (docs/architecture/schematic-editor.md's "The real action
 * set" section) on top of the schematic canvas: search/
 * browse the hosted symbol library (internal/symbollib, R-LIB-5/6/9), pick
 * one to arm the placement tool, then click the canvas to place it --
 * mirrors ../panels/FootprintPanel.tsx's exact pattern for the PCB side.
 * The tool stays armed after each placement so several instances of the
 * same part can be dropped in a row; Cancel (or Escape) disarms it.
 */
export function SymbolPanel({ engine }: SymbolPanelProps) {
  const [mode, setMode] = useState<SchToolMode>("select");
  const [writeAccess, setWriteAccess] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<SymbolSearchResult[]>([]);
  const [armed, setArmed] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = (m: SchToolMode) => {
      setMode(m);
      if (m !== "symbol") setArmed(null);
    };
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode(engine.currentToolMode);
    refreshAccess();
    const unsubs = [engine.events.on("toolModeChanged", refreshMode), engine.events.on("leaseChanged", setWriteAccess)];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  useEffect(() => {
    let cancelled = false;
    const timer = setTimeout(() => {
      searchSymbols(query)
        .then((r) => {
          if (!cancelled) setResults(r);
        })
        .catch((e: unknown) => {
          if (!cancelled) setError(e instanceof Error ? e.message : String(e));
        });
    }, 250);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [query]);

  const disabled = !engine || !writeAccess;

  function place(id: string) {
    setArmed(id);
    setError(null);
    engine?.setSymbolToPlace(id);
    engine?.setToolMode("symbol");
  }

  function cancel() {
    setArmed(null);
    engine?.setSymbolToPlace(null);
    engine?.setToolMode("select");
  }

  return (
    <PanelSection title="Place Symbol" badge="Phase 3">
      <div className="flex flex-col gap-2">
        <input
          type="text"
          placeholder="Search, e.g. resistor, op-amp, GND"
          value={query}
          disabled={disabled}
          onChange={(e) => setQuery(e.target.value)}
          className="border border-app-line bg-app-sunk px-1.5 py-1 text-xs text-app-text disabled:opacity-40"
        />

        {armed && mode === "symbol" && (
          <div className="flex items-center justify-between border border-app-line bg-app-accent-soft px-2 py-1 text-[11px] text-app-accent">
            <span className="truncate" title={armed}>
              Placing {armed}
            </span>
            <button type="button" onClick={cancel} className="shrink-0 cursor-pointer hover:opacity-80">
              Cancel
            </button>
          </div>
        )}

        {error && <p className="text-[11px] text-err">{error}</p>}

        <ul className="flex max-h-48 flex-col gap-1 overflow-y-auto">
          {results.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                disabled={disabled}
                onClick={() => place(r.id)}
                title={r.description}
                className="flex w-full cursor-pointer flex-col border border-app-line bg-transparent px-2 py-1 text-left text-xs text-app-text hover:bg-app-hover disabled:pointer-events-none disabled:opacity-30"
              >
                <span className="truncate">{r.name}</span>
                <span className="truncate font-mono text-[10px] text-app-faint">
                  {r.library} · {r.pin_count} pins{r.is_power ? " · power" : ""}
                </span>
              </button>
            </li>
          ))}
        </ul>

        <p className="text-[11px] text-app-faint">
          Each click places one instance with an auto-assigned reference designator; the tool stays armed for
          placing more -- Cancel or Esc to stop.
        </p>
      </div>
    </PanelSection>
  );
}
