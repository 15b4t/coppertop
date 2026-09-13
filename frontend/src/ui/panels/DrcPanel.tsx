import { useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { runDRC, type DrcResponse, type DrcViolation } from "../api";
import { Button } from "../kit";

export interface DrcPanelProps {
  engine: PCBViewerEngine | null;
  projectId: string;
}

/**
 * Real batch DRC (docs/architecture/manufacturing-and-batch-tooling.md's
 * "The sandbox: two KiCad builds, not one" section): runs
 * kicad-cli against the project's current live state via backend/cmd/
 * server/drc.go and lists every violation, mapped back to this session's
 * live UUID index server-side (each item's on_canvas flag). Clicking an
 * on-canvas item pans the view there (engine.centerOn) -- it does not
 * select the object (no canvas hit-test exists for most violation kinds,
 * e.g. a board-edge clearance issue that names no single object), so this
 * is "look at roughly where the problem is," not "select the object."
 * Can take up to ~90s on a large board -- see api.ts's runDRC doc comment.
 * Lives directly in the right sidebar's "DRC" tab (RightSidebar.tsx) -- no
 * PanelSection wrapper, since the tab itself is the section label.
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

  const allItems = result ? [...result.violations, ...result.unconnected_items] : [];
  const errorCount = allItems.filter((v) => v.severity === "error").length;
  const warningCount = allItems.length - errorCount;

  return (
    <div>
      <div className="flex items-center gap-4 border-b border-app-line px-2.5 py-2.5">
        <div>
          <div className="font-mono text-[19px] leading-none text-err">{errorCount}</div>
          <div className="font-heading text-[10px] tracking-[.11em] text-app-dim uppercase">Errors</div>
        </div>
        <div>
          <div className="font-mono text-[19px] leading-none text-warn">{warningCount}</div>
          <div className="font-heading text-[10px] tracking-[.11em] text-app-dim uppercase">Warnings</div>
        </div>
        <div className="flex-1" />
        <Button size="sm" disabled={running} onClick={() => void run()}>
          {running ? "Running…" : "Run DRC"}
        </Button>
      </div>

      <div className="p-2.5">
        {running && (
          <p className="text-[11px] text-app-faint">Running DRC… (can take up to ~90s on a large board)</p>
        )}
        {error && <p className="text-[11px] text-err">{error}</p>}

        {result && (
          <>
            <p className="mb-2 text-xs text-app-dim">
              checked with {result.build_used}, KiCad {result.kicad_version}
            </p>
            <ViolationList title="Violations" items={result.violations} engine={engine} />
            <ViolationList title="Unconnected items" items={result.unconnected_items} engine={engine} />
            {allItems.length === 0 && <p className="text-xs text-ok">No violations found.</p>}
          </>
        )}

        <p className="mt-3 text-[11px] text-app-faint">
          Runs a real kicad-cli pass against the board as it currently stands in this session (not the last saved
          revision).
        </p>
      </div>
    </div>
  );
}

function ViolationList({ title, items, engine }: { title: string; items: DrcViolation[]; engine: PCBViewerEngine | null }) {
  if (items.length === 0) return null;
  return (
    <div className="mb-3 flex flex-col gap-1.5">
      <span className="font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">{title}</span>
      {items.map((v, vi) => (
        <div key={`${v.type}-${vi}`} className="border border-app-line-soft p-1.5">
          <div className="flex items-center justify-between gap-2 text-[12.5px] text-app-text">
            <span className="truncate">{v.description}</span>
            <span
              className={`shrink-0 font-mono text-[9.5px] tracking-wide uppercase ${
                v.severity === "error" ? "text-err" : "text-warn"
              }`}
            >
              {v.severity}
            </span>
          </div>
          {v.items.map((item, ii) => (
            <button
              key={`${item.uuid}-${ii}`}
              type="button"
              disabled={!item.on_canvas}
              onClick={() => engine?.centerOn(item.pos.x, item.pos.y)}
              title={item.on_canvas ? "Click to jump to this location" : "Not resolvable to a live object on canvas"}
              className="mt-0.5 block w-full cursor-pointer truncate pl-2 text-left font-mono text-[10.5px] text-app-dim hover:text-app-text disabled:cursor-default disabled:text-app-faint disabled:hover:text-app-faint"
            >
              {item.description}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
