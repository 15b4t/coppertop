import { useState } from "react";
import type { SchematicViewerEngine } from "../../engine/schematic/engine";
import { runERC, runNetlist, type ErcResponse, type ErcViolation, type NetlistResponse } from "../api";
import { PanelSection } from "./PanelSection";

export interface SchNetlistErcPanelProps {
  engine: SchematicViewerEngine | null;
  projectId: string;
}

/**
 * Real batch netlist generation + ERC (R-SCH-5/R-SCH-6, architecture
 * Δ3's "delegate to kicad-cli" decision) -- mirrors ../panels/DrcPanel.tsx's
 * exact pattern (run button, loading state, real report) against the
 * schematic's own endpoints. ERC's violations nest per sheet (unlike DRC's
 * flat array); clicking an on-canvas item pans there (engine.centerOn) the
 * same way DrcPanel's own violation list does.
 */
export function SchNetlistErcPanel({ engine, projectId }: SchNetlistErcPanelProps) {
  const [netlist, setNetlist] = useState<NetlistResponse | null>(null);
  const [erc, setErc] = useState<ErcResponse | null>(null);
  const [running, setRunning] = useState<"netlist" | "erc" | null>(null);
  const [error, setError] = useState<string | null>(null);

  async function runNetlistClick() {
    setRunning("netlist");
    setError(null);
    try {
      setNetlist(await runNetlist(projectId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(null);
    }
  }

  async function runErcClick() {
    setRunning("erc");
    setError(null);
    try {
      setErc(await runERC(projectId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(null);
    }
  }

  const totalErcViolations = erc ? erc.sheets.reduce((n, s) => n + s.violations.length, 0) : 0;

  return (
    <PanelSection title="Netlist / ERC" badge="Phase 3" defaultOpen={false}>
      <div className="flex flex-col gap-2">
        <div className="flex gap-2">
          <button
            type="button"
            disabled={running !== null}
            onClick={() => void runNetlistClick()}
            className="flex-1 rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-50"
          >
            {running === "netlist" ? "Generating…" : "Generate Netlist"}
          </button>
          <button
            type="button"
            disabled={running !== null}
            onClick={() => void runErcClick()}
            className="flex-1 rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-50"
          >
            {running === "erc" ? "Checking…" : "Run ERC"}
          </button>
        </div>

        {error && <p className="text-[11px] text-red-400">{error}</p>}

        {netlist && (
          <p className="text-xs text-neutral-400">
            {netlist.components.length} component(s), {netlist.nets.length} net(s) (via {netlist.build_used})
          </p>
        )}

        {erc && (
          <>
            <p className="text-xs text-neutral-400">
              {totalErcViolations === 0 ? "No ERC violations found." : `${totalErcViolations} violation(s) found`}{" "}
              (KiCad {erc.kicad_version})
            </p>
            {erc.sheets.map((sheet) => (
              <ErcViolationList key={sheet.uuid_path} items={sheet.violations} engine={engine} />
            ))}
          </>
        )}

        <p className="text-[11px] text-neutral-500">
          Runs a real kicad-cli pass against the schematic as it currently stands in this session (not the last
          saved revision).
        </p>
      </div>
    </PanelSection>
  );
}

function ErcViolationList({ items, engine }: { items: ErcViolation[]; engine: SchematicViewerEngine | null }) {
  if (items.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      {items.map((v, vi) => (
        <div key={`${v.type}-${vi}`} className="rounded bg-neutral-800/60 p-1.5">
          <div className="flex items-center justify-between text-xs text-neutral-200">
            <span className="truncate">{v.description}</span>
            <span className="ml-2 shrink-0 text-[10px] text-neutral-500">{v.severity}</span>
          </div>
          {v.items.map((item, ii) => (
            <button
              key={`${item.uuid}-${ii}`}
              type="button"
              disabled={!item.on_canvas}
              onClick={() => engine?.centerOn(item.pos.x, item.pos.y)}
              title={item.on_canvas ? "Click to jump to this location" : "Not resolvable to a live object on canvas"}
              className="block w-full truncate pl-2 text-left text-[11px] text-neutral-400 hover:text-neutral-200 disabled:cursor-default disabled:text-neutral-600 disabled:hover:text-neutral-600"
            >
              {item.description}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
