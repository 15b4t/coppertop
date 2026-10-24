import { useRef, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { askAssistant, proposeFixes } from "../api";
import { FEATURES } from "../features";
import { Button } from "../kit";
import { AiProposalCard } from "./AiProposalCard";
import { segmentAnswer, type AssistantAnswer, type ProposalResult } from "../assistantStream";

const SUGGESTIONS = [
  "Why does DRC fail on this board?",
  "Review this board before fab",
  "Summarize the open DRC violations by category",
  "Which nets are still unrouted?",
];

interface Turn {
  question: string;
  progress: string[];
  answer?: AssistantAnswer;
  proposal?: ProposalResult;
  error?: string;
}

export interface AiAssistantPanelProps {
  /** Null on the schematic sidebar (no PCB engine): citations then render but cannot jump. */
  engine?: PCBViewerEngine | null;
  projectId?: string;
}

/**
 * The analysis-only assistant (Phase 6 Track B). It reads the board through server-side queries and real DRC
 * and answers in text; it cannot change the board (no write path exists for it). Every answer shows its
 * evidence: cited objects are clickable, citations the server could not find are shown struck-through, and an
 * answer with no valid citation carries an "unsourced" warning. Behind VITE_ENABLE_AI_ASSISTANT.
 */
export function AiAssistantPanel({ engine = null, projectId }: AiAssistantPanelProps) {
  const [turns, setTurns] = useState<Turn[]>([]);
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);

  const update = (i: number, f: (t: Turn) => Turn) => setTurns((ts) => ts.map((t, j) => (j === i ? f(t) : t)));

  async function ask(question: string) {
    const q = question.trim();
    if (!q || busy || !projectId) return;
    const idx = turns.length;
    setTurns((ts) => [...ts, { question: q, progress: [] }]);
    setInput("");
    setBusy(true);
    abort.current = new AbortController();
    try {
      await askAssistant(
        projectId,
        q,
        (e) => {
          if (e.type === "status") update(idx, (t) => ({ ...t, progress: [...t.progress, e.stage] }));
          else if (e.type === "tool") update(idx, (t) => ({ ...t, progress: [...t.progress, `checked ${e.name}`] }));
          else if (e.type === "answer") update(idx, (t) => ({ ...t, answer: e.answer }));
        },
        { signal: abort.current.signal },
      );
    } catch (e) {
      if (!(e instanceof DOMException && e.name === "AbortError")) {
        update(idx, (t) => ({ ...t, error: e instanceof Error ? e.message : String(e) }));
      }
    } finally {
      setBusy(false);
      abort.current = null;
    }
  }

  async function propose() {
    if (busy || !projectId) return;
    const idx = turns.length;
    setTurns((ts) => [...ts, { question: "Propose fixes for DRC errors", progress: [] }]);
    setBusy(true);
    abort.current = new AbortController();
    try {
      await proposeFixes(
        projectId,
        [],
        (e) => {
          if (e.type === "status") update(idx, (t) => ({ ...t, progress: [...t.progress, e.stage] }));
          else if (e.type === "tool") update(idx, (t) => ({ ...t, progress: [...t.progress, `used ${e.name}`] }));
          else if (e.type === "proposal") update(idx, (t) => ({ ...t, proposal: e.result }));
          else if (e.type === "error") update(idx, (t) => ({ ...t, error: e.code === "DRC_UNAVAILABLE" ? "DRC is unavailable right now." : e.code }));
        },
        abort.current.signal,
      );
    } catch (e) {
      if (!(e instanceof DOMException && e.name === "AbortError")) {
        update(idx, (t) => ({ ...t, error: e instanceof Error ? e.message : String(e) }));
      }
    } finally {
      setBusy(false);
      abort.current = null;
    }
  }

  const jump = (id: string) => engine?.focusFootprint(id);

  return (
    <div className="flex h-full flex-col">
      <div className="border-b border-app-line bg-ai-soft px-2.5 py-2">
        <div className="font-heading text-[10.5px] font-semibold tracking-[.12em] text-ai uppercase">Analysis</div>
        <div className="mt-0.5 font-mono text-[11px] leading-snug">
          Read-only. Answers cite evidence; DRC results come from real kicad-cli.
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-2.5">
        {FEATURES.aiProposals && (
          <div className="mb-2">
            <Button size="sm" variant="solid" disabled={busy || !projectId} onClick={() => void propose()}>
              Propose fixes for DRC errors
            </Button>
          </div>
        )}
        {turns.length === 0 && (
          <div className="flex flex-col gap-1.5">
            {SUGGESTIONS.map((s) => (
              <button
                key={s}
                type="button"
                disabled={busy || !projectId}
                onClick={() => void ask(s)}
                className="cursor-pointer border border-app-line px-2 py-1.5 text-left text-[12px] text-app-text hover:bg-app-hover disabled:opacity-50"
              >
                {s}
              </button>
            ))}
          </div>
        )}
        {turns.map((t, i) => (
          <div key={i} className="mb-3">
            <div className="mb-1 text-[12px] font-semibold text-app-text">{t.question}</div>
            {t.proposal && projectId && <AiProposalCard engine={engine} projectId={projectId} result={t.proposal} />}
            {!t.answer && !t.proposal && !t.error && (
              <div className="font-mono text-[11px] text-app-dim">{t.progress.at(-1) ?? "starting…"}</div>
            )}
            {t.error && <div className="text-[12px] text-err">{t.error}</div>}
            {t.answer && (
              <div>
                {t.answer.outcome !== "answered" && (
                  <div className="mb-1 text-[11.5px] text-warn">
                    Stopped early ({t.answer.stop_reason ?? t.answer.outcome}); this answer may be incomplete.
                  </div>
                )}
                {t.answer.unsourced && t.answer.outcome === "answered" && (
                  <div className="mb-1 text-[11.5px] text-warn">Unsourced: this answer cites no verified object.</div>
                )}
                {!t.answer.drc_ran && (
                  <div className="mb-1 text-[11.5px] text-app-dim">DRC was not available for this answer.</div>
                )}
                <p className="text-[12.5px] leading-relaxed whitespace-pre-wrap text-app-text">
                  {segmentAnswer(t.answer.text, t.answer.citations).map((seg, k) =>
                    seg.kind === "text" ? (
                      <span key={k}>{seg.text}</span>
                    ) : seg.valid ? (
                      <button
                        key={k}
                        type="button"
                        title={seg.cite === "id" ? `Jump to ${seg.id}` : `DRC violation ${seg.id}`}
                        onClick={() => seg.cite === "id" && jump(seg.id)}
                        className="mx-0.5 cursor-pointer border border-ai px-1 font-mono text-[10.5px] text-ai"
                      >
                        {seg.cite === "id" ? seg.id.slice(0, 8) : seg.id}
                      </button>
                    ) : (
                      <span key={k} title="Not found on this board" className="mx-0.5 font-mono text-[10.5px] text-err line-through">
                        {seg.id.slice(0, 8)}
                      </span>
                    ),
                  )}
                </p>
              </div>
            )}
          </div>
        ))}
      </div>

      <form
        className="sticky bottom-0 border-t border-app-line bg-app-panel px-2.5 py-2"
        onSubmit={(e) => {
          e.preventDefault();
          void ask(input);
        }}
      >
        <div className="flex gap-1.5">
          <input
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="Ask about this board…"
            maxLength={4000}
            disabled={busy || !projectId}
            className="h-[27px] flex-1 border border-app-line bg-app-sunk px-2 text-[12px] text-app-text disabled:opacity-50"
          />
          {busy ? (
            <button
              type="button"
              onClick={() => abort.current?.abort()}
              className="h-[27px] shrink-0 cursor-pointer border border-app-line px-2 text-[12px] text-app-text"
            >
              Stop
            </button>
          ) : (
            <button
              type="submit"
              disabled={!input.trim() || !projectId}
              className="flex h-[27px] w-[27px] shrink-0 cursor-pointer items-center justify-center border border-ai bg-ai text-app-panel disabled:opacity-50"
            >
              →
            </button>
          )}
        </div>
      </form>
    </div>
  );
}
