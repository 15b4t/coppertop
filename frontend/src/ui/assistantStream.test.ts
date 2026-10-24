import { describe, expect, it } from "vitest";
import { SseParser, segmentAnswer } from "./assistantStream";

describe("SseParser", () => {
  it("parses frames split across arbitrary chunk boundaries", () => {
    const p = new SseParser();
    const wire = 'event: status\ndata: {"stage":"thinking"}\n\nevent: tool\ndata: {"name":"board_summary"}\n\n';
    const events = [];
    for (let i = 0; i < wire.length; i += 3) events.push(...p.push(wire.slice(i, i + 3)));
    expect(events).toEqual([
      { type: "status", stage: "thinking" },
      { type: "tool", name: "board_summary" },
    ]);
  });

  it("handles CRLF and skips malformed or unknown frames", () => {
    const p = new SseParser();
    const events = p.push(
      'event: tool\r\ndata: not json\r\n\r\nevent: weird\r\ndata: {"a":1}\r\n\r\nevent: tool\r\ndata: {"name":"x"}\r\n\r\n',
    );
    expect(events).toEqual([{ type: "tool", name: "x" }]);
  });

  it("returns the answer payload", () => {
    const p = new SseParser();
    const [ev] = p.push('event: answer\ndata: {"text":"hi","unsourced":true,"outcome":"answered"}\n\n');
    expect(ev.type).toBe("answer");
    if (ev.type === "answer") expect(ev.answer.text).toBe("hi");
  });
});

describe("segmentAnswer", () => {
  it("marks citations valid only when the server said so", () => {
    const segs = segmentAnswer("See [id:a1] and [v:v2], also [id:zz].", [
      { kind: "object", id: "a1", valid: true },
      { kind: "violation", id: "v2", valid: true },
      { kind: "object", id: "zz", valid: false },
    ]);
    expect(segs.filter((s) => s.kind === "cite").map((s) => s.kind === "cite" && s.valid)).toEqual([true, true, false]);
    expect(segs[0]).toEqual({ kind: "text", text: "See " });
    expect(segs.at(-1)).toEqual({ kind: "text", text: "." });
  });

  it("treats a citation the server never checked as invalid, and handles null", () => {
    const segs = segmentAnswer("x [id:q]", null);
    expect(segs[1]).toEqual({ kind: "cite", cite: "id", id: "q", valid: false });
  });
});

describe("proposal events", () => {
  it("parses proposal and error events", () => {
    const p = new SseParser();
    const evs = p.push('event: proposal\ndata: {"outcome":"cleared","proposal_id":"prop-1"}\n\nevent: error\ndata: {"code":"DRC_UNAVAILABLE"}\n\n');
    expect(evs[0]).toMatchObject({ type: "proposal", result: { outcome: "cleared" } });
    expect(evs[1]).toEqual({ type: "error", code: "DRC_UNAVAILABLE" });
  });
});
