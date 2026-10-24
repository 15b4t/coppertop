/** Wire types and parsing for the analysis assistant's SSE stream (backend/cmd/server/assistant.go). */

export interface AssistantCitation {
  kind: "object" | "violation";
  id: string;
  valid: boolean;
}

export interface AssistantAnswer {
  text: string;
  citations: AssistantCitation[] | null;
  unsourced: boolean;
  hallucinated_ids: number;
  outcome: "answered" | "stopped_ceiling" | "model_error" | "cancelled";
  stop_reason?: string;
  doc_version: number;
  drc_ran: boolean;
  model: string;
}

export interface ViolationBrief {
  id: string;
  type: string;
  severity: string;
  category: string;
  items: string[];
  target: boolean;
}

export interface ProposalResult {
  outcome: "cleared" | "partial" | "no_fix_found" | "regressed" | "stopped_ceiling" | "model_error" | "unsafe_skipped";
  stop_reason?: string;
  proposal_id?: string;
  ops?: { name: string; target?: string; params?: unknown }[];
  diff: { created: string[] | null; deleted: string[] | null; modified: string[] | null; ops: number };
  targeted: number;
  cleared: number;
  introduced_errors: number;
  introduced_warnings: number;
  errors_before: number;
  errors_after: number;
  delta: { cleared: ViolationBrief[]; introduced: ViolationBrief[]; unchanged_count: number };
  summary: string;
  citations: AssistantCitation[] | null;
  hallucinated_ids: number;
  not_attempted: { category: string; count: number; reason: string }[] | null;
  drc_runs: number;
  model: string;
  base_doc_version: number;
}

/** GET proposal: the result plus the real .kicad_pcb text diff (capped server-side). */
export interface ProposalView extends ProposalResult {
  diff_text: string;
  diff_truncated: boolean;
  status: string;
}

export type AssistantEvent =
  | { type: "status"; stage: string }
  | { type: "tool"; name: string }
  | { type: "answer"; answer: AssistantAnswer }
  | { type: "proposal"; result: ProposalResult }
  | { type: "error"; code: string };

/**
 * Incremental SSE parser: feed it decoded text chunks as they arrive (frames may split anywhere); it returns
 * the events completed by that chunk. Malformed frames and unknown event names are skipped, never thrown.
 */
export class SseParser {
  private buf = "";

  push(chunk: string): AssistantEvent[] {
    this.buf += chunk.replace(/\r\n/g, "\n");
    const out: AssistantEvent[] = [];
    let i: number;
    while ((i = this.buf.indexOf("\n\n")) >= 0) {
      const frame = this.buf.slice(0, i);
      this.buf = this.buf.slice(i + 2);
      const ev = parseFrame(frame);
      if (ev) out.push(ev);
    }
    return out;
  }
}

function parseFrame(frame: string): AssistantEvent | null {
  let name = "";
  const data: string[] = [];
  for (const line of frame.split("\n")) {
    if (line.startsWith("event:")) name = line.slice(6).trim();
    else if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
  }
  if (!name || data.length === 0) return null;
  let payload: unknown;
  try {
    payload = JSON.parse(data.join("\n"));
  } catch {
    return null;
  }
  if (typeof payload !== "object" || payload === null) return null;
  const p = payload as Record<string, unknown>;
  if (name === "status" && typeof p.stage === "string") return { type: "status", stage: p.stage };
  if (name === "tool" && typeof p.name === "string") return { type: "tool", name: p.name };
  if (name === "answer" && typeof p.text === "string") return { type: "answer", answer: p as unknown as AssistantAnswer };
  if (name === "proposal" && typeof p.outcome === "string") return { type: "proposal", result: p as unknown as ProposalResult };
  if (name === "error" && typeof p.code === "string") return { type: "error", code: p.code };
  return null;
}

/** One piece of rendered answer text: plain text, or a citation the UI can make clickable. */
export type AnswerSegment = { kind: "text"; text: string } | { kind: "cite"; cite: "id" | "v"; id: string; valid: boolean };

const CITE_RE = /\[(id|v):([^\]\s]+)\]/g;

/** Splits answer text on [id:...]/[v:...] citations, marking each valid or not from the server's check. */
export function segmentAnswer(text: string, citations: AssistantCitation[] | null): AnswerSegment[] {
  const valid = new Map<string, boolean>();
  for (const c of citations ?? []) valid.set(`${c.kind === "object" ? "id" : "v"}:${c.id}`, c.valid);
  const out: AnswerSegment[] = [];
  let last = 0;
  for (const m of text.matchAll(CITE_RE)) {
    const start = m.index ?? 0;
    if (start > last) out.push({ kind: "text", text: text.slice(last, start) });
    out.push({ kind: "cite", cite: m[1] as "id" | "v", id: m[2], valid: valid.get(`${m[1]}:${m[2]}`) === true });
    last = start + m[0].length;
  }
  if (last < text.length) out.push({ kind: "text", text: text.slice(last) });
  return out;
}
