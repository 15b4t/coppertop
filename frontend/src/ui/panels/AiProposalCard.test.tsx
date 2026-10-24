import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AiProposalCard } from "./AiProposalCard";
import type { ProposalResult } from "../assistantStream";

vi.mock("../api", () => ({
  getProposal: vi.fn(async () => ({ ...base, diff_text: "@@ line 3 @@\n context\n-old\n+new", diff_truncated: false, status: "open" })),
  mergeProposal: vi.fn(),
  rejectProposal: vi.fn(async () => undefined),
}));
import { mergeProposal, rejectProposal } from "../api";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const base: ProposalResult = {
  outcome: "cleared",
  proposal_id: "prop-1",
  ops: [{ name: "move_component", target: "fp1", params: { x: 1, y: 2 } }],
  diff: { created: null, deleted: null, modified: ["fp1"], ops: 1 },
  targeted: 1,
  cleared: 1,
  introduced_errors: 0,
  introduced_warnings: 0,
  errors_before: 14,
  errors_after: 13,
  delta: {
    cleared: [{ id: "v1", type: "clearance", severity: "error", category: "clearance", items: ["fp1"], target: true }],
    introduced: [],
    unchanged_count: 12,
  },
  summary: "Moved [id:fp1] back. Also [id:ghost].",
  citations: [
    { kind: "object", id: "fp1", valid: true },
    { kind: "object", id: "ghost", valid: false },
  ],
  hallucinated_ids: 1,
  not_attempted: [{ category: "unrouted", count: 2, reason: "needs the router" }],
  drc_runs: 2,
  model: "scripted/oracle",
  base_doc_version: 0,
};

const engine = { focusFootprint: vi.fn(), selectFootprints: vi.fn() } as never;

describe("AiProposalCard", () => {
  it("shows a verified proposal with its real-DRC numbers, delta, diff and not-attempted list", async () => {
    render(<AiProposalCard engine={engine} projectId="p" result={base} />);
    expect(screen.getByText("Cleared every targeted violation")).toBeTruthy();
    expect(screen.getByText(/Errors 14 → 13/)).toBeTruthy();
    expect(screen.getByText(/12 unchanged/)).toBeTruthy();
    expect(screen.getByText(/Not attempted, and why \(1\)/)).toBeTruthy();
    await waitFor(() => expect(screen.getByText("+new")).toBeTruthy());
    expect(screen.getByText("-old")).toBeTruthy();
    // An unverifiable citation is struck through, not clickable.
    expect(screen.getByText("ghost").className).toContain("line-through");
  });

  it("never offers Merge for a proposal that was not presented", () => {
    render(<AiProposalCard engine={engine} projectId="p" result={{ ...base, outcome: "regressed", proposal_id: undefined }} />);
    expect(screen.queryByText("Merge")).toBeNull();
    expect(screen.getByText(/introduced new errors/)).toBeTruthy();
  });

  it("merges, reports success, and cannot merge twice", async () => {
    vi.mocked(mergeProposal).mockResolvedValue({ merged: true, docVersion: 3 });
    render(<AiProposalCard engine={engine} projectId="p" result={base} />);
    fireEvent.click(screen.getByText("Merge"));
    await waitFor(() => expect(screen.getByText(/Merged\./)).toBeTruthy());
    expect(screen.queryByText("Merge")).toBeNull();
    expect(mergeProposal).toHaveBeenCalledWith("p", "prop-1");
  });

  it("tells the user when the board changed first, and does not claim a merge", async () => {
    vi.mocked(mergeProposal).mockResolvedValue({ merged: false, reason: "stale" });
    render(<AiProposalCard engine={engine} projectId="p" result={base} />);
    fireEvent.click(screen.getByText("Merge"));
    await waitFor(() => expect(screen.getByText(/board changed after this was proposed/)).toBeTruthy());
    expect(screen.queryByText(/Merged\./)).toBeNull();
  });

  it("reject discards without merging", async () => {
    render(<AiProposalCard engine={engine} projectId="p" result={base} />);
    fireEvent.click(screen.getByText("Reject"));
    await waitFor(() => expect(screen.getByText(/Discarded/)).toBeTruthy());
    expect(rejectProposal).toHaveBeenCalledWith("p", "prop-1");
    expect(mergeProposal).not.toHaveBeenCalled();
  });
});
