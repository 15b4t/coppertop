# Phase 5 Plan — Manufacturing Output & Sourcing

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 5 Plan (the *what* and *why*)

**Version:** v0.1.0 (draft for review)

**Status:** Planned; not formally started, but **R-MFG-1 is now fully built and shipped**: Gerber and
drill export (2026-09-01), then pick-and-place export, BOM export, a fabrication-drawing PDF, a real
5-gate pre-flight readiness check (R-MFG-4), and a combined "Generate package" download (2026-09-02,
`backend/cmd/server/manufacturing_export.go`/`manufacturing_readiness.go`, wired to real frontend
downloads) — all out of sequence, built ahead of this phase's own start, not as part of a planned
Phase 5 kickoff. Each output was verified against real kicad-cli invocation and real-browser-tested
end to end (see `tmp/planning/architecture_and_ai_feature_build_checklist.md` Track 2 for citations).
Distributor pricing/stock integration (R-MFG-2/3) remains unbuilt, blocked on an open legal question
(which API, ToS/caching terms), not an engineering task. This phase's own dependency (Phase 4) is not
satisfied — Phase 4 has not started — so this out-of-sequence work should not be read as this phase
itself having formally started.

**Depends on:** Phase 4 (`docs/plan/phase_04.md`), complete. This is the last phase of the
Flux-competitive arc described in `docs/ROADMAP.md` — its exit gate is that roadmap's finish line.

---

## 1. Purpose

Manufacturing output is only meaningful once a board can actually be finished, which is why this
phase is last. This is also where the arc's second success claim ("real board, real vendor, it
works") gets tested against physical reality rather than a test suite.

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| **S5-1** | A board designed entirely in this tool (Phases 2-4's output) is fabricated by a real vendor and works. At least one, but treated as a real gate, not a demo — if it doesn't work, that's a finding to act on, not a footnote. |
| **S5-2** | Gerber/drill/pick-and-place/BOM export, run through `kicad-cli`'s own export path (Phase 2's batch-tooling boundary, `docs/architecture/phase_02.md` Δ3), opens cleanly in a real fab's DFM checker or viewer — checked against at least one real fab, not just a Gerber viewer. |
| **S5-3** | The pre-manufacturing check (R-MFG-4) catches at least one class of real, planted error (a missing drill file, an unrouted net) before a user would otherwise pay to fabricate it. |

## 3. Decisions Already Taken

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-5** | **BOM and parts sourcing are in scope for this arc.** | Highest perceived-value-to-cost ratio available among the remaining draft scope — consistently praised in competitor reviews, and the work is API integration against a distributor, not new algorithms, unlike most of Phases 3-4. |

## 4. Functional Requirements (R-MFG)

- **R-MFG-1** Gerber, drill, pick-and-place, and BOM export via `kicad-cli`.
- **R-MFG-2** Distributor API integration for pricing, stock, and lifecycle status.
- **R-MFG-3** Per-project BOM with part number assignment and alternates.
- **R-MFG-4** Pre-manufacturing check in plain language, run before export, not after.

## 5. Non-Functional Requirements

| Metric | Target |
| --- | --- |
| Full manufacturing export (Gerber+drill+P&P+BOM), medium board | ≤ 15s |
| Distributor pricing/stock lookup, per BOM line | ≤ 2s, with a visible loading state beyond that — never a silent hang |

Data safety and security requirements are unchanged from Phase 2 (`docs/plan/phase_02.md` §7.2-7.3).

## 6. Risks and Open Questions

| ID | Item | Why it matters | Mitigation / Status |
| --- | --- | --- | --- |
| OQ-5 | Which distributor API? Pricing, rate limits, and terms differ materially, and some prohibit caching or resale of returned data. | Blocks R-MFG-2's implementation and possibly its cost model. | **Open.** Owner: Product. Read the actual terms of service for pricing/caching restrictions before integrating, not after — this is a contract question, not just a technical integration choice. |

## 7. Exit Gate

S5-1, S5-2, and S5-3 all pass. This closes the arc described in `docs/ROADMAP.md` — at this point
an experienced PCB designer can design, route, check, and fabricate a real board in this tool
without touching desktop KiCad, which is the arc's original positioning claim made testable and
actually tested, not just asserted.
