import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { runDRC, type DrcResponse } from "../api";
import { Button, ViolationList } from "../kit";
import type { Violation } from "../../shared/violations";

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
  const [liveViolations, setLiveViolations] = useState<Violation[]>([]);

  useEffect(() => {
    if (!engine) return;
    return engine.events.on("liveViolationsChanged", setLiveViolations);
  }, [engine]);

  const jump = (pos: { x: number; y: number }) => engine?.centerOn(pos.x, pos.y);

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
          <div className="font-mono text-[19px] leading-none text-err">{result ? errorCount : "–"}</div>
          <div className="font-heading text-[10px] tracking-[.11em] text-app-dim uppercase">Errors</div>
        </div>
        <div>
          <div className="font-mono text-[19px] leading-none text-warn">{result ? warningCount : "–"}</div>
          <div className="font-heading text-[10px] tracking-[.11em] text-app-dim uppercase">Warnings</div>
        </div>
        <div className="flex-1" />
        <Button size="sm" disabled={running} onClick={() => void run()}>
          {running ? (
            <>
              <span className="inline-block h-2.5 w-2.5 animate-spin rounded-full border border-current border-t-transparent" />
              Running…
            </>
          ) : (
            "Run DRC"
          )}
        </Button>
      </div>

      <div className="p-2.5">
        {liveViolations.length > 0 && (
          <div className="mb-4 border-b border-dashed border-app-line pb-3">
            <p className="mb-1.5 text-[10px] tracking-[.11em] text-app-dim uppercase">
              Live checks while you edit (advisory, not part of the counts above)
            </p>
            <ViolationList items={liveViolations} onJump={jump} />
          </div>
        )}

        {running && (
          <p className="text-[11px] text-app-faint">Running DRC… (can take up to ~90s on a large board)</p>
        )}
        {error && <p className="text-[11px] text-err">{error}</p>}

        {result && (
          <>
            <p className="mb-2 text-xs text-app-dim">
              checked with {result.build_used}, KiCad {result.kicad_version}
            </p>
            <ViolationList title="Violations" items={result.violations} onJump={jump} />
            <ViolationList title="Unconnected items" items={result.unconnected_items} onJump={jump} />
            {allItems.length === 0 && <p className="text-xs text-ok">No violations found.</p>}
          </>
        )}

        <p className="mt-3 text-[11px] text-app-faint">
          Checks the board as it is right now, including unsaved changes.
        </p>
      </div>
    </div>
  );
}
