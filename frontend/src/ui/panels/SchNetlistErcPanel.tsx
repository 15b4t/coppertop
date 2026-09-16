import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../../engine/schematic/engine";
import { runERC, runNetlist, type ErcResponse, type NetlistResponse } from "../api";
import { Button, ViolationList } from "../kit";
import type { Violation } from "../../shared/violations";

export interface SchNetlistErcPanelProps {
  engine: SchematicViewerEngine | null;
  projectId: string;
}

/**
 * Real batch netlist generation + ERC (R-SCH-5/R-SCH-6,
 * docs/architecture/schematic-editor.md's "Netlist and ERC: delegated, not
 * reimplemented" section) -- mirrors ../panels/DrcPanel.tsx's
 * exact pattern (run button, loading state, real report) against the
 * schematic's own endpoints. ERC's violations nest per sheet (unlike DRC's
 * flat array); clicking an on-canvas item pans there (engine.centerOn) the
 * same way DrcPanel's own violation list does. Lives directly in the left
 * sidebar's "Netlist / ERC" tab (SchematicSidebar.tsx) -- no PanelSection
 * wrapper, since the tab itself is the section label.
 */
export function SchNetlistErcPanel({ engine, projectId }: SchNetlistErcPanelProps) {
  const [netlist, setNetlist] = useState<NetlistResponse | null>(null);
  const [erc, setErc] = useState<ErcResponse | null>(null);
  const [running, setRunning] = useState<"netlist" | "erc" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [liveViolations, setLiveViolations] = useState<Violation[]>([]);

  useEffect(() => {
    if (!engine) return;
    return engine.events.on("liveViolationsChanged", setLiveViolations);
  }, [engine]);

  const jump = (pos: { x: number; y: number }) => engine?.centerOn(pos.x, pos.y);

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
    <div className="p-2.5">
      <div className="mb-2 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
        Netlist / ERC
      </div>
      <div className="flex flex-col gap-2">
        {liveViolations.length > 0 && (
          <div>
            <p className="mb-1.5 text-[10px] tracking-[.11em] text-app-faint uppercase">
              Live findings (this browser, advisory)
            </p>
            <ViolationList items={liveViolations} onJump={jump} />
          </div>
        )}

        <div className="flex gap-1.5">
          <Button size="sm" disabled={running !== null} onClick={() => void runNetlistClick()} className="flex-1">
            {running === "netlist" ? "Generating…" : "Generate Netlist"}
          </Button>
          <Button size="sm" disabled={running !== null} onClick={() => void runErcClick()} className="flex-1">
            {running === "erc" ? "Checking…" : "Run ERC"}
          </Button>
        </div>

        {error && <p className="text-[11px] text-err">{error}</p>}

        {netlist && (
          <p className="text-xs text-app-dim">
            {netlist.components.length} component(s), {netlist.nets.length} net(s) (via {netlist.build_used})
          </p>
        )}

        {erc && (
          <>
            <p className="text-xs text-app-dim">
              {totalErcViolations === 0 ? "No ERC violations found." : `${totalErcViolations} violation(s) found`}{" "}
              (KiCad {erc.kicad_version})
            </p>
            {erc.sheets.map((sheet) => (
              <ViolationList key={sheet.uuid_path} items={sheet.violations} onJump={jump} />
            ))}
          </>
        )}

        <p className="text-[11px] text-app-faint">
          Runs a real kicad-cli pass against the schematic as it currently stands in this session (not the last
          saved revision).
        </p>
      </div>
    </div>
  );
}
