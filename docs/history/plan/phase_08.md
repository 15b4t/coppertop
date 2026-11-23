# Phase 8 Plan — Sourcing & Distributor Integration

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 8 Plan (the *what* and *why*)

**Version:** v1.0.0 (split out of the old, combined "Phase 5 — Manufacturing Output & Sourcing" plan
as part of the 2026-09-09 docs restructure — see `docs/history/ROADMAP.md`)

**Status:** Planned. Not started. This is the scope that stayed unbuilt when the rest of the old
Phase 5 draft (Gerber/drill/pick-and-place/BOM/readiness export) shipped early — see
`plan/phase_05.md`, now "Manufacturing Output," for that as-built record.

**Depends on:** Phase 5 (Manufacturing Output), done. This phase needs the BOM plumbing Phase 5
already built (BOM export derived from schematic symbol fields, keyed by symbol UUID) — it does not
depend on Phase 7 (Live DRC & Tier-2 Routing); sourcing and routing are unrelated concerns that
happen to share a roadmap.

---

## 1. Purpose

BOM and parts sourcing were judged, in the original planning, to have the highest perceived-value-
to-cost ratio among remaining scope: it's API integration against a distributor's catalog, not new
algorithmic work, unlike most of Phases 3-4/7. That rationale (D-5, carried forward from the original
combined phase) still holds and is why this has a real phase number rather than being cut or pushed
to "future expansions."

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| S8-1 | A real BOM, for a real board built in this tool, returns real pricing and stock data from a real distributor, cached and displayed within the latency budget (§5). |
| S8-2 | Per-project BOM supports assigning a specific distributor part number per line, with at least one alternate part, and this survives a project reload. |
| S8-3 | Lifecycle status (active / NRND / obsolete) is surfaced per BOM line where the distributor's API provides it, not silently dropped. |

## 3. Decisions already taken

| ID | Decision | Rationale |
| --- | --- | --- |
| D-5 | BOM and parts sourcing are in scope for this arc. | Highest perceived-value-to-cost ratio available among the original draft's remaining scope — the work is API integration, not new algorithms. |

## 4. Functional Requirements (carried forward as R-MFG-2/3, unrenamed so existing cross-references still resolve)

- **R-MFG-2** Distributor API integration for pricing, stock, and lifecycle status.
- **R-MFG-3** Per-project BOM with part-number assignment and alternates.

## 5. Non-Functional Requirements

| Metric | Target |
| --- | --- |
| Distributor pricing/stock lookup, per BOM line | ≤ 2s, with a visible loading state beyond that — never a silent hang. |
| Caching | **Platform-wide, keyed by part number, not per account** — it is public catalog data, and per-account caching multiplies external cost for no benefit (`docs/architecture.md` §7.3, already designed even though this phase is unbuilt). TTL respects the distributor's actual terms of service; this is a contract constraint, not a tuning knob to optimize freely. |

Data safety and security requirements are unchanged from Phase 2's platform requirements.

## 6. Risks and Open Questions

| ID | Item | Why it matters | Status |
| --- | --- | --- | --- |
| **OQ-5** | **Which distributor API?** Pricing, rate limits, and terms differ materially between distributors, and some prohibit caching or resale of returned data outright. | This is the actual blocker on this entire phase, not a footnote — R-MFG-2 cannot be implemented, and the caching design above cannot be finalized, until a distributor is chosen and its ToS is actually read for caching/resale restrictions. | **Open.** Owner: Product. This is a contract-review question, not a technical integration choice, and should be resolved before any engineering time is spent here. |

## 7. Explicit Non-Goals (this phase)

- ❌ Manufacturing export itself (Gerber/drill/pick-and-place/BOM generation) — already done, Phase 5.
- ❌ Multiple distributors in v1 — pick one, per OQ-5, before considering a second.
- ❌ Automated purchasing/checkout flows — this phase is pricing/stock/lifecycle visibility only.

## 8. Exit Gate

S8-1, S8-2, and S8-3 all pass, with OQ-5 resolved and documented (which distributor, and why its ToS
permits the caching design in §5) before implementation starts, not discovered partway through.
