import { useState } from "react";
import { syncPcbApply, syncPcbPreview, type SyncDiffResponse } from "../api";
import { PanelSection } from "./PanelSection";

export interface SyncPcbPanelProps {
  projectId: string;
}

/**
 * Update-PCB-from-schematic (Phase 3 slice 5, architecture/phase_03.md
 * Δ4) -- forward instantiation only (a netlist component missing from the
 * board becomes a new footprint; net-reassignment on already-placed pads
 * is a disclosed, not-yet-built follow-up). Preview first (R-SCH-7's own
 * "reviewable change preview before it is applied"), then an explicit
 * Apply step. Newly added footprints land in a staging grid with no real
 * placement -- the netlist carries no position hint at all, same
 * limitation real KiCad's own "Update PCB from Schematic" has for new
 * parts.
 *
 * Sync-apply mutates the board's live session directly over plain HTTP
 * (cmd/server/syncpcb.go's own LogSyncedMutation, not the WS envelope
 * path) -- if this PCB editor is open in the same tab the sync ran from,
 * it won't see the new footprints until the page is reloaded, the same
 * way it wouldn't see another user's Save from a different tab either.
 */
export function SyncPcbPanel({ projectId }: SyncPcbPanelProps) {
  const [diff, setDiff] = useState<SyncDiffResponse | null>(null);
  const [running, setRunning] = useState<"preview" | "apply" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [appliedRefs, setAppliedRefs] = useState<string[] | null>(null);

  async function preview() {
    setRunning("preview");
    setError(null);
    setAppliedRefs(null);
    try {
      setDiff(await syncPcbPreview(projectId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(null);
    }
  }

  async function apply() {
    setRunning("apply");
    setError(null);
    try {
      const result = await syncPcbApply(projectId);
      setAppliedRefs(result.added);
      setDiff(result.skipped);
      if (Object.keys(result.failed).length > 0) {
        setError(`Some components failed: ${Object.entries(result.failed).map(([ref, msg]) => `${ref} (${msg})`).join(", ")}`);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(null);
    }
  }

  return (
    <PanelSection title="Update PCB from Schematic" badge="Phase 3" defaultOpen={false}>
      <div className="flex flex-col gap-2">
        <button
          type="button"
          disabled={running !== null}
          onClick={() => void preview()}
          className="rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-50"
        >
          {running === "preview" ? "Generating netlist…" : "Preview Changes"}
        </button>

        {error && <p className="text-[11px] text-red-400">{error}</p>}

        {appliedRefs && appliedRefs.length > 0 && (
          <p className="text-xs text-green-400">
            Added: {appliedRefs.join(", ")}. Reload the page to see them on canvas.
          </p>
        )}

        {diff && (
          <>
            {diff.to_add.length > 0 && (
              <div>
                <p className="text-[11px] font-semibold tracking-wide text-neutral-500 uppercase">
                  To add ({diff.to_add.length})
                </p>
                {diff.to_add.map((c) => (
                  <p key={c.ref} className="truncate text-[11px] text-neutral-300">
                    {c.ref} — {c.value} ({c.footprint_id})
                  </p>
                ))}
                <button
                  type="button"
                  disabled={running !== null}
                  onClick={() => void apply()}
                  className="mt-1 rounded bg-blue-700 px-2 py-1 text-xs text-white hover:bg-blue-600 disabled:pointer-events-none disabled:opacity-50"
                >
                  {running === "apply" ? "Applying…" : `Add ${diff.to_add.length} footprint(s)`}
                </button>
              </div>
            )}
            {diff.unresolved.length > 0 && (
              <div>
                <p className="text-[11px] font-semibold tracking-wide text-neutral-500 uppercase">
                  Unresolved ({diff.unresolved.length})
                </p>
                {diff.unresolved.map((c) => (
                  <p key={c.ref} className="truncate text-[11px] text-yellow-500">
                    {c.ref} — footprint {c.footprint_id || "(none set)"} not in the hosted library
                  </p>
                ))}
              </div>
            )}
            {diff.to_remove.length > 0 && (
              <div>
                <p className="text-[11px] font-semibold tracking-wide text-neutral-500 uppercase">
                  On board, not in schematic ({diff.to_remove.length})
                </p>
                <p className="text-[11px] text-neutral-400">{diff.to_remove.join(", ")}</p>
              </div>
            )}
            {diff.to_add.length === 0 && diff.unresolved.length === 0 && diff.to_remove.length === 0 && (
              <p className="text-xs text-neutral-400">Board and schematic already match.</p>
            )}
          </>
        )}

        <p className="text-[11px] text-neutral-500">
          Matches by reference designator (single-sheet scope). Net reassignment on existing pads is not yet
          implemented; a footprint no longer in the schematic is flagged here, never removed automatically.
        </p>
      </div>
    </PanelSection>
  );
}
