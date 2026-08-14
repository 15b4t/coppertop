import { useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { runDRC, type DrcResponse, type DrcViolation } from "../api";
import { PanelSection } from "./PanelSection";

export interface DrcPanelProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

/**
 * Real batch DRC (docs/plan/phase_02.md §4.2, architecture Δ3): runs
 * kicad-cli against the project's current live state via backend/cmd/
 * server/drc.go and lists every violation, mapped back to this session's
 * live UUID index server-side (each item's on_canvas flag). Clicking an
 * on-canvas item pans the view there (engine.centerOn) -- it does not
 * select the object (no canvas hit-test exists for most violation kinds,
 * e.g. a board-edge clearance issue that names no single object), so this
 * is "look at roughly where the problem is," not "select the object."
 * Can take up to ~90s on a large board -- see api.ts's runDRC doc comment.
 */
export function DrcPanel({ engine, projectId }: DrcPanelProps) {
  const [result, setResult] = useState<DrcResponse | null>(null);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function run() {
    setRunning(true);
    setError(null);
    try {
      setResult(await runDRC(projectId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(false);
    }
  }

  const totalViolations = result ? result.violations.length + result.unconnected_items.length : 0;

  return (
    <PanelSection title="Design Rule Check" badge="Phase 2" defaultOpen={false}>
      <div className="flex flex-col gap-2">
        <button
          type="button"
          disabled={running}
          onClick={() => void run()}
          className="rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-50"
        >
          {running ? "Running DRC… (can take up to ~90s on a large board)" : "Run DRC"}
        </button>

        {error && <p className="text-[11px] text-red-400">{error}</p>}

        {result && (
          <>
            <p className="text-xs text-neutral-400">
              {totalViolations === 0 ? "No violations found." : `${totalViolations} issue(s) found`} (checked with{" "}
              {result.build_used}, KiCad {result.kicad_version})
            </p>
            <ViolationList title="Violations" items={result.violations} engine={engine} />
            <ViolationList title="Unconnected items" items={result.unconnected_items} engine={engine} />
          </>
        )}

        <p className="text-[11px] text-neutral-500">
          Runs a real kicad-cli pass against the board as it currently stands in this session (not the last saved
          revision).
        </p>
      </div>
    </PanelSection>
  );
}

function ViolationList({ title, items, engine }: { title: string; items: DrcViolation[]; engine: PCBViewerEngine | null }) {
  if (items.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-semibold tracking-wide text-neutral-500 uppercase">{title}</span>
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
