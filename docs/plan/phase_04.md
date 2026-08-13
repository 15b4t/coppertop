# Phase 4 Plan — Live DRC & Tier-2 Routing

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 4 Plan (the *what* and *why*)

**Version:** v0.1.0 (draft for review)

**Status:** Planned. Not started. **Feasibility is gated on Phase 2's tier-2 latency spike**
(`docs/plan/phase_02.md` §8) — this document assumes that spike has already reported by the time
this phase is picked up, and its scope should be re-checked against the spike's actual numbers
before implementation starts, not built on the strength of this draft alone.

**Depends on:** Phase 2 (`docs/plan/phase_02.md`, including the tier-2 spike) and Phase 3
(`docs/plan/phase_03.md`), both complete.

---

## 1. Purpose

This is the differentiator against Flux — the thing that, if it works, is the actual reason an
experienced designer would switch. It is also, per RK-3, the load-bearing risk of the entire arc:
if the latency gate below cannot be met, D-1 gets revisited here, not shipped slow and called done.

Everything in this phase is additive on top of a board that can already be fully designed
(Phase 2 + Phase 3) — this phase makes routing *feel* good, it doesn't make routing *possible* for
the first time.

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| **S4-1** | Tier-2 clearance query + walkaround meets the p99 latency gate (§5) on the `large` corpus board, on the reference hardware defined in Phase 1's performance gates (`docs/plan/phase_01.md` §10.3) — not just in this sandbox's GPU-less environment (see that document's T-12 acceptance note for why this distinction matters). |
| **S4-2** | A usability comparison — the same routing task, timed, in this tool versus desktop KiCad, run by someone who already routes boards for a living — does not come back clearly worse. This is deliberately not "faster than KiCad" (an unrealistic bar for a first release) but "not a regression an expert would notice and complain about." |
| **S4-3** | The escape-hatch mode (§4, R-PCB-11) is exercised in the usability comparison at least once and does not read as more frustrating than KiCad's own DRC-violation handling. |

## 3. Decisions Already Taken

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-2** | **Push-and-shove (tier 3) is out**, permanently, not just for this phase. | Multi-person-year implementation cost; KiCad's own push-and-shove is GPLv3 and cannot be linked into a commercial frontend (the same arm's-length-subprocess reasoning that makes batch `kicad-cli` invocation acceptable, D-6 in `docs/plan/phase_02.md`, does not apply to linking a routing *algorithm* the way it applies to invoking a *tool* — there is no equivalent "just shell out to it" option for an interactive, sub-frame-latency operation); server-side shoving cannot meet frame latency regardless of licensing. **Same legal-review flag as D-6**: the licensing reasoning here is directionally sound but has not had actual legal sign-off, and unlike D-6 there is no subprocess escape hatch available if the reasoning turns out wrong — this decision is a harder floor than D-6's. |

(D-1, defined in `docs/plan/phase_02.md`, governs this phase directly: tier-1 shipped in Phase 2 as
a standalone milestone; this phase's tier-2 is the gate for calling the overall arc's routing story
complete.)

## 4. Functional Requirements (R-PCB, continued from Phase 2's R-PCB-1..9)

- **R-PCB-10** Live clearance model: net classes, per-net overrides, board setup rules — a defined
  subset of KiCad's custom rules DSL (the subset is itself a deliverable, see OQ-6, not an
  implementation detail to figure out along the way).
- **R-PCB-11** An obstacle index over active-layer copper, queried at pointer-move rate, location
  determined by Phase 2's spike (`docs/architecture/phase_04.md`'s open question).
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
| Live clearance visualization update | ≤ 16ms (matches sustained pan/zoom's frame budget, Phase 1 §10.3) |

## 6. Risks and Open Questions

| ID | Item | Why it matters | Mitigation / Status |
| --- | --- | --- | --- |
| **RK-3** | **Tier-2 routing misses its latency gate.** | It is the differentiator and the gate for calling the routing story of this arc done (D-1). | **Primary mitigation already executed**: Phase 2's spike (`docs/plan/phase_02.md` §8) measured this against the `large` board *before* this phase was estimated in detail, specifically so the answer informs this phase's architecture rather than being discovered mid-build. If the spike's answer was "not achievable even client-side," this phase's scope (R-PCB-10..14) needs to be revisited against that finding before any of the work below starts — do not proceed on this document's requirements list as if the spike vindicated it without checking. |
| OQ-6 | Which subset of KiCad's custom design rules DSL does tier-2 support? | Determines R-PCB-10's real scope — "a defined subset" is not itself a design. | **Open.** Owner: Backend. This is a real, user-facing design decision (which rules an experienced designer would notice missing), not just an implementation detail — resolve with product input, not unilaterally. |
| (carried from architecture) | Client-side vs. server-side obstacle index (`docs/architecture/phase_04.md`). | Determines whether R-PCB-11 is even the right shape of requirement. | **Should already be answered by Phase 2's spike by the time this phase starts.** If it isn't, that spike is this phase's actual first task, not a historical input. |

## 7. Explicit Non-Goals (this phase)

- ❌ Push-and-shove / autorouting (D-2, permanent).
- ❌ Controlled impedance and high-speed design features (differential pairs, length matching — deferred beyond this arc, `docs/ROADMAP.md`).
- ❌ Manufacturing export, BOM, sourcing (Phase 5).

## 8. Exit Gate

S4-1, S4-2, and S4-3 all pass. If S4-1 cannot pass on real reference hardware (not this sandbox),
that is a valid, complete outcome for this gate only if it comes with a revisited D-1/scope decision
recorded here — "we tried, it doesn't work as scoped, here's what we're doing instead" — not a
silent ship of something slower than the gate without saying so.
