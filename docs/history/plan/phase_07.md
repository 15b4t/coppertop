# Phase 7 Plan — Live DRC & Tier-2 Routing

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 7 Plan (the *what* and *why*)

**Version:** v0.2.0 (renumbered 2026-09-09 from Phase 4 as part of the whole-roadmap restructure —
`docs/history/ROADMAP.md`, `docs/architecture.md`, and every `docs/history/plan/phase_0N.md` were rewritten together
because the original phase numbering had drifted from what was actually built and shipped. This is a
renumbering-and-reference-correction pass: the routing engineering content itself is unchanged from
the original Phase 4 plan, since nothing about the routing work itself has changed, only its position
in the sequence.)

**Status:** In progress, not exit-gated. The gating tier-2 latency spike has reported (2026-08-13,
`docs/history/spikes/phase02_tier2_latency_spike.md`) — Candidate A (client-side obstacle index) is confirmed
feasible with large margin (client-side query p99 ≈0.001-0.002ms vs. a same-machine server
round-trip floor of p99 ≈0.9-1.2ms, against the ≤8ms budget), resolving this phase's single
load-bearing open question before implementation starts, exactly as this document originally
required. This phase's scope (§4) has not been re-checked against the spike's actual numbers since it
reported — do that before starting, not on the strength of this draft alone; the spike's own explicit
limitations (no real browser/GPU measured, no real network hop measured) still apply.

**Real progress so far** (not yet exit-gated — none of S7-1/S7-2/S7-3 below have been run):
snap-to-pad/track-with-net-inheritance and per-layer trace/via rendering shipped 2026-09-16
(`frontend/src/engine/routingSnap.ts`, commit `0823f00`); live clearance checking/highlighting while
drawing a trace shipped the same day (`frontend/src/engine/clearanceCheck.ts`) — a real client-side
obstacle index (R-PCB-11, `ClearanceIndex`, built once per trace-draw gesture and queried at
pointer-move rate — a plain per-move linear scan against the `large` corpus board's real object count
measured ~4ms/call same-machine, non-negligible against the ≤16ms visualization budget in §5, so the
bucketed index isn't optional polish here), a real per-project clearance value threaded from the
"Default" net class (a real subset of R-PCB-10, not the full rules-DSL OQ-6 still asks for), and the
keep-out highlight itself (R-PCB-14). **Not done**: R-PCB-12 (hard-refuse + hull-offset walkaround)
and R-PCB-13 (the escape hatch) — the live check is advisory only and never blocks a commit; OQ-6
(which rules-DSL subset) is still open; per-net overrides and board-setup rules from R-PCB-10 aren't
modeled at all, only the flat per-net-class fields already in `internal/kicadpro`.

Real per-KiCad-layer visibility + layer-gated selection shipped 2026-09-17 (commits `3c023d8`,
`a5f9846`, `4d7f858`, `88cb27c`), resolving `docs/history/plan/phase_01.md`'s OQ-5 and closing the gap flagged
in the manual UI walkthrough (`tmp/testing/issues.md`, item 7): the sidebar's "Layers" panel is no
longer 8 rendering-category toggles but real per-layer rows — F.Cu, B.Cu, F.SilkS, B.SilkS, F.CrtYd,
B.CrtYd, Edge.Cuts, plus an "Other Text" catch-all for board-level User/Dwgs/Cmts/Eco text — backed by
real per-segment silk/courtyard side data (new `RoleCourtyard` buffer, `RoleSilk` stride 5→6,
`backend/internal/view`) that didn't exist before. Hiding a layer also makes its objects
unselectable (`frontend/src/engine/hittest.ts`'s `filterVisibleEntries`), a locked product decision,
not a KiCad-style "active layer" concept. Two real design calls made along the way: a footprint stays
one whole-bbox-clickable unit (unselectable only once *none* of its own layers are visible, not the
moment any one is hidden) rather than true per-sub-element hit-testing; today's independent
Traces/Vias/Copper-Arcs/Zones toggles are gone, folded entirely into the per-real-layer toggles
(a real, disclosed capability loss — no more "hide vias only" — that's a KiCad "Objects" tab's job,
out of scope here). **Explicitly and permanently out of scope for this pass, disclosed, not an
oversight**: F.Mask/B.Mask/F.Paste/B.Paste/F.Fab/B.Fab and User/Dwgs/Cmts/Eco *shape* primitives —
zero extraction pipeline exists for any of them, and this product's positioning (KiCad parity is not
the goal) doesn't justify building one for a canvas that isn't the manufacturing output path.

**Depends on:** Phase 2 (`docs/history/plan/phase_02.md`, including the tier-2 spike), complete. Phase 3
(`docs/history/plan/phase_03.md`) is substantially built but has not formally passed its own exit gate (S3-5
usability check never run) — see that document's status line. This phase's actual technical
prerequisites (a working object lifecycle protocol and a real schematic→netlist→PCB path to route
against) are present regardless. **Not dependent on Phase 6 (AI-Assisted Design)** — the two phases
touch unrelated parts of the system and neither blocks the other; Phase 6 is sequenced ahead of this
one for product-priority reasons (`docs/history/ROADMAP.md`'s Positioning/Sequencing rationale), not a
technical dependency.

---

## 1. Purpose

This is the differentiator against Flux — the thing that, if it works, is the actual reason an
experienced designer would switch. It is also, per RK-3, the load-bearing risk of the entire arc: if
the latency gate below cannot be met, D-1 gets revisited here, not shipped slow and called done.

Everything in this phase is additive on top of a board that can already be fully designed
(Phases 2-3) — this phase makes routing *feel* good, it doesn't make routing *possible* for the first
time.

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| **S7-1** | Tier-2 clearance query + walkaround meets the p99 latency gate (§5) on the `large` corpus board, on the reference hardware defined in Phase 1's performance gates (`docs/history/plan/phase_01.md`) — not just in this sandbox's GPU-less environment. |
| **S7-2** | A usability comparison — the same routing task, timed, in this tool versus desktop KiCad, run by someone who already routes boards for a living — does not come back clearly worse. This is deliberately not "faster than KiCad" (an unrealistic bar for a first release) but "not a regression an expert would notice and complain about." |
| **S7-3** | The escape-hatch mode (§4, R-PCB-11) is exercised in the usability comparison at least once and does not read as more frustrating than KiCad's own DRC-violation handling. |

## 3. Decisions Already Taken

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-2** | **Push-and-shove (tier 3) is out**, permanently, not just for this phase. | Multi-person-year implementation cost; KiCad's own push-and-shove is GPLv3 and cannot be linked into a commercial frontend (the same arm's-length-subprocess reasoning that makes batch `kicad-cli` invocation acceptable does not apply to linking a routing *algorithm* the way it applies to invoking a *tool* — there is no equivalent "just shell out to it" option for an interactive, sub-frame-latency operation); server-side shoving cannot meet frame latency regardless of licensing. **Same legal-review flag as Phase 2's batch-tooling decision**: the licensing reasoning here is directionally sound but has not had actual legal sign-off, and unlike that decision there is no subprocess escape hatch available if the reasoning turns out wrong — this decision is a harder floor. |

(D-1, defined in Phase 2's plan doc: tier-1 shipped in Phase 2 as a standalone milestone; this phase's
tier-2 is the gate for calling the overall arc's routing story complete.)

## 4. Functional Requirements (R-PCB, continued from Phase 2's R-PCB-1..9)

- **R-PCB-10** Live clearance model: net classes, per-net overrides, board setup rules — a defined
  subset of KiCad's custom rules DSL (the subset is itself a deliverable, see OQ-6, not an
  implementation detail to figure out along the way).
- **R-PCB-11** An obstacle index over active-layer copper, queried at pointer-move rate, location
  confirmed client-side by Phase 2's spike.
- **R-PCB-12** Trace head refuses illegal positions by default; walks around obstacles via
  hull-offset tangent paths.
- **R-PCB-13** **An escape hatch**: a mode where illegal geometry is permitted and highlighted
  rather than hard-blocked. A hard-refusal-with-no-override is more frustrating than KiCad's own
  behavior, which would lose the ease-of-use argument this whole arc is built on.
- **R-PCB-14** Live clearance visualization (highlight keep-out regions around the trace head as it
  moves, not just after the fact).

## 5. Non-Functional Requirements

| Metric | Target |
| --- | --- |
| **Tier-2 clearance query + walkaround, p99** | **≤ 8ms** — the load-bearing gate; see §6. |
| Ratsnest recompute on component move | ≤ 16ms |
| Live clearance visualization update | ≤ 16ms (matches sustained pan/zoom's frame budget, Phase 1's performance gates) |

## 6. Risks and Open Questions

| ID | Item | Why it matters | Mitigation / Status |
| --- | --- | --- | --- |
| **RK-3** | **Tier-2 routing misses its latency gate.** | It is the differentiator and the gate for calling the routing story of this arc done (D-1). | **Resolved favorably.** The spike (`docs/history/spikes/phase02_tier2_latency_spike.md`) found Candidate A comfortably inside the ≤8ms p99 budget by roughly three to four orders of magnitude of headroom — this phase's scope (R-PCB-10..14) proceeds as drafted, not revisited, since the spike vindicated the assumption rather than contradicting it. The spike's own caveats (no real browser/GPU, no real network hop) mean this is strong evidence, not a substitute for confirming the same margin holds once a real client-side implementation and a real network are both in the loop. |
| OQ-6 | Which subset of KiCad's custom design rules DSL does tier-2 support? | Determines R-PCB-10's real scope — "a defined subset" is not itself a design. | **Still open** — not resolved by the latency spike, which measured transport cost only. Owner: Backend/Product. |
| (carried from architecture) | Client-side vs. server-side obstacle index. | Determines whether R-PCB-11 is even the right shape of requirement. | **Resolved: client-side (Candidate A)**, per the spike. R-PCB-11 is the right shape of requirement as drafted. |

## 7. Explicit Non-Goals (this phase)

- ❌ Push-and-shove / autorouting (D-2, permanent).
- ❌ Controlled impedance and high-speed design features (differential pairs, length matching —
  deferred beyond this arc, `docs/history/ROADMAP.md`).
- ❌ Manufacturing export, BOM, sourcing — Manufacturing Output (Phase 5) is already done; Sourcing
  & Distributor Integration (Phase 8) is separate, unstarted, and not this phase's concern.

## 8. Exit Gate

S7-1, S7-2, and S7-3 all pass. If S7-1 cannot pass on real reference hardware (not this sandbox),
that is a valid, complete outcome for this gate only if it comes with a revisited D-1/scope decision
recorded here — "we tried, it doesn't work as scoped, here's what we're doing instead" — not a
silent ship of something slower than the gate without saying so.
