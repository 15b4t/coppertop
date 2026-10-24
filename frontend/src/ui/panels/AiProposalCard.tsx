import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { getProposal, mergeProposal, rejectProposal } from "../api";
import { segmentAnswer, type ProposalResult, type ProposalView, type ViolationBrief } from "../assistantStream";
import { Button } from "../kit";

const OUTCOME_COPY: Record<ProposalResult["outcome"], string> = {
  cleared: "Cleared every targeted violation",
  partial: "Cleared some of the targeted violations",
  no_fix_found: "No fix found",
  regressed: "Not presented: the attempted fix introduced new errors",
  stopped_ceiling: "Stopped at a limit before a verified fix",
  model_error: "The assistant could not complete the run",
  unsafe_skipped: "Nothing in scope is safe to auto-fix",
};

export interface AiProposalCardProps {
  engine: PCBViewerEngine | null;
  projectId: string;
  result: ProposalResult;
}

function Delta({ title, items, tone }: { title: string; items: ViolationBrief[]; tone: "ok" | "bad" }) {
  if (items.length === 0) return null;
  return (
    <div className="mb-1.5">
      <div className={`text-[11px] font-semibold uppercase ${tone === "ok" ? "text-ok" : "text-err"}`}>
        {title} ({items.length})
      </div>
      {items.slice(0, 8).map((v) => (
        <div key={v.id} className="font-mono text-[11px] text-app-text">
          {v.target ? "◎ " : ""}
          {v.type} · {v.severity}
        </div>
      ))}
      {items.length > 8 && <div className="font-mono text-[11px] text-app-dim">…and {items.length - 8} more</div>}
    </div>
  );
}

/**
 * Review surface for one assistant proposal (Phase 6 Track E). A proposal is only ever shown as reviewable when
 * the server verified its exact bytes with real kicad-cli DRC; everything here is read from that verification.
 * Merge replays the ops on the live board as ordinary undoable commands (Ctrl+Z undoes them one by one).
 * Approval is always required: there is no auto-apply.
 */
export function AiProposalCard({ engine, projectId, result }: AiProposalCardProps) {
  const [view, setView] = useState<ProposalView | null>(null);
  const [state, setState] = useState<"open" | "merged" | "rejected" | "stale">("open");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const presentable = result.outcome === "cleared" || result.outcome === "partial";
  const pid = result.proposal_id;

  useEffect(() => {
    if (!presentable || !pid) return;
    let live = true;
    getProposal(projectId, pid)
      .then((v) => live && setView(v))
      .catch((e) => live && setError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, [presentable, pid, projectId]);

  async function merge() {
    if (!pid) return;
    setBusy(true);
    setError(null);
    try {
      const out = await mergeProposal(projectId, pid);
      if (out.merged) setState("merged");
      else if (out.reason === "stale") setState("stale");
      else setError("The proposal could not be merged. The board was not changed.");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  async function reject() {
    if (!pid) return;
    setBusy(true);
    try {
      await rejectProposal(projectId, pid);
      setState("rejected");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  const modified = result.diff.modified ?? [];
  const created = result.diff.created ?? [];
  const deleted = result.diff.deleted ?? [];

  return (
    <div className="border border-app-line p-2">
      <div className="mb-1 text-[12.5px] font-semibold text-app-text">{OUTCOME_COPY[result.outcome]}</div>
      {result.stop_reason && <div className="mb-1 text-[11.5px] text-app-dim">{result.stop_reason}</div>}
      {presentable && (
        <div className="mb-1.5 font-mono text-[11px] text-app-dim">
          Errors {result.errors_before} → {result.errors_after} · verified by real DRC ({result.drc_runs} run
          {result.drc_runs === 1 ? "" : "s"})
        </div>
      )}

      {result.summary && (
        <p className="mb-1.5 text-[12px] leading-relaxed whitespace-pre-wrap text-app-text">
          {segmentAnswer(result.summary, result.citations).map((seg, k) =>
            seg.kind === "text" ? (
              <span key={k}>{seg.text}</span>
            ) : seg.valid ? (
              <button
                key={k}
                type="button"
                onClick={() => seg.cite === "id" && engine?.focusFootprint(seg.id)}
                className="mx-0.5 cursor-pointer border border-ai px-1 font-mono text-[10.5px] text-ai"
              >
                {seg.cite === "id" ? seg.id.slice(0, 8) : seg.id}
              </button>
            ) : (
              <span key={k} className="mx-0.5 font-mono text-[10.5px] text-err line-through">
                {seg.id.slice(0, 8)}
              </span>
            ),
          )}
        </p>
      )}

      {presentable && (
        <>
          <div className="mb-1.5">
            <Delta title="Cleared" items={result.delta.cleared} tone="ok" />
            <Delta title="Introduced" items={result.delta.introduced} tone="bad" />
            <div className="font-mono text-[11px] text-app-dim">{result.delta.unchanged_count} unchanged</div>
          </div>
          <div className="mb-1.5 text-[11.5px] text-app-text">
            {result.diff.ops} edit{result.diff.ops === 1 ? "" : "s"}: {modified.length} modified, {created.length} created,{" "}
            {deleted.length} deleted.{" "}
            {modified.length > 0 && (
              <button type="button" className="cursor-pointer underline" onClick={() => engine?.selectFootprints(modified)}>
                Select modified parts
              </button>
            )}
          </div>
          {view && (
            <details className="mb-1.5">
              <summary className="cursor-pointer text-[11.5px] text-app-dim">File changes (.kicad_pcb text)</summary>
              <pre className="max-h-48 overflow-auto bg-app-sunk p-1.5 font-mono text-[10.5px] leading-snug">
                {view.diff_text.split("\n").map((l, i) => (
                  <div key={i} className={l.startsWith("+") ? "text-ok" : l.startsWith("-") ? "text-err" : "text-app-dim"}>
                    {l || " "}
                  </div>
                ))}
                {view.diff_truncated && <div className="text-warn">… diff truncated</div>}
              </pre>
            </details>
          )}
        </>
      )}

      {result.not_attempted && result.not_attempted.length > 0 && (
        <details className="mb-1.5">
          <summary className="cursor-pointer text-[11.5px] text-app-dim">Not attempted, and why ({result.not_attempted.length})</summary>
          {result.not_attempted.map((n, i) => (
            <div key={i} className="mt-0.5 text-[11px] text-app-text">
              <span className="font-mono">
                {n.category} ×{n.count}
              </span>{" "}
              — {n.reason}
            </div>
          ))}
        </details>
      )}

      {error && <div className="mb-1 text-[11.5px] text-err">{error}</div>}
      {presentable && state === "open" && (
        <div className="flex gap-1.5">
          <Button size="sm" variant="solid" disabled={busy} onClick={() => void merge()}>
            Merge
          </Button>
          <Button size="sm" variant="ghost" disabled={busy} onClick={() => void reject()}>
            Reject
          </Button>
        </div>
      )}
      {state === "merged" && <div className="text-[12px] text-ok">Merged. Each edit is a normal undoable step (Ctrl+Z).</div>}
      {state === "rejected" && <div className="text-[12px] text-app-dim">Discarded. The board was not changed.</div>}
      {state === "stale" && (
        <div className="text-[12px] text-warn">The board changed after this was proposed, so it was not merged. Propose again.</div>
      )}
    </div>
  );
}
