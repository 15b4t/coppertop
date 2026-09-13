import { useEffect, useState } from "react";
import type { PCBViewerEngine, ToolMode } from "../../engine/engine";
import { searchFootprints, type FootprintSearchResult } from "../api";
import { PanelSection } from "./PanelSection";

export interface FootprintPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * CREATE_FOOTPRINT (docs/architecture/session-and-protocol.md's "The
 * object lifecycle protocol" section) on top of the canvas: search/browse
 * the hosted footprint library (internal/footprintlib, R-LIB-1/2/4), pick
 * one to arm the placement tool, then click the canvas to place it --
 * engine.ts's footprintToPlace/footprintPlacementPoint own the actual
 * gesture. F.Cu only in this first cut (session.ErrUnsupportedLayer would
 * reject anything else) -- back-side placement needs the same mirror
 * transform Phase 1's FLIP_COMPONENT already implements, deliberately not
 * duplicated here without dedicated verification (see backend's own
 * disclosed scope note). The tool stays armed after each placement so
 * several instances of the same part can be dropped in a row; Cancel (or
 * Escape) disarms it.
 */
export function FootprintPanel({ engine }: FootprintPanelProps) {
  const [mode, setMode] = useState<ToolMode>("select");
  const [writeAccess, setWriteAccess] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<FootprintSearchResult[]>([]);
  const [armed, setArmed] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const refreshMode = (m: ToolMode) => {
      setMode(m);
      // Escape (or switching to any other tool) leaves "footprint" mode
      // without going through this panel's own cancel() -- clear the
      // stale "Placing X" banner state here too, not just the engine's own
      // footprintToPlace (already cleared by cancelActiveTool only for the
      // in-progress click point, not the armed id, since re-arming always
      // happens through place() below regardless).
      if (m !== "footprint") setArmed(null);
    };
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refreshMode(engine.currentToolMode);
    refreshAccess();
    const unsubs = [engine.events.on("toolModeChanged", refreshMode), engine.events.on("leaseChanged", setWriteAccess)];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  // A search-input effect is the standard "fetch on a debounced value"
  // pattern; the cleanup's `cancelled` flag discards a stale in-flight
  // response if the query changes again before it resolves.
  useEffect(() => {
    let cancelled = false;
    const timer = setTimeout(() => {
      searchFootprints(query)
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
    engine?.setFootprintToPlace(id);
    engine?.setToolMode("footprint");
  }

  function cancel() {
    setArmed(null);
    engine?.setFootprintToPlace(null);
    engine?.setToolMode("select");
  }

  return (
    <PanelSection title="Place Footprint" badge="Phase 2">
      <div className="flex flex-col gap-2">
        <input
          type="text"
          placeholder="Search, e.g. 0805 resistor"
          value={query}
          disabled={disabled}
          onChange={(e) => setQuery(e.target.value)}
          className="border border-app-line bg-app-sunk px-1.5 py-1 text-xs text-app-text disabled:opacity-40"
        />

        {armed && mode === "footprint" && (
          <div className="flex items-center justify-between border border-app-line bg-app-accent-soft px-2 py-1 text-[11px] text-app-accent">
            <span className="truncate" title={armed}>
              Placing {armed} on F.Cu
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
                  {r.library} · {r.pad_count} pads
                </span>
              </button>
            </li>
          ))}
        </ul>

        <p className="text-[11px] text-app-faint">
          Front copper (F.Cu) only in this first cut. Each click places one instance; the tool stays armed for
          placing more -- Cancel or Esc to stop.
        </p>
      </div>
    </PanelSection>
  );
}
