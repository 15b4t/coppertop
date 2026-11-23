# Phase 4 Architecture — Live DRC & Tier-2 Routing

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 4 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_03.md`](phase_03.md) and everything it builds on. Read the full chain
first.

**Version:** v0.1.0 (draft)

**Status:** Planned; not yet built. **Δ1's open question is resolved** — the tier-2 latency spike
(`docs/history/spikes/phase02_tier2_latency_spike.md`, 2026-08-13) answered it directly: client-side obstacle
index (Candidate A), by a wide margin. The rest of this document (Δ2-Δ5) can now be treated as this
phase's actual working design, not a hypothesis pending an unresolved precondition.

---

## Δ1. Obstacle Index Location — Resolved: Candidate A (client-side)

The ≤8ms p99 gate (`docs/history/plan/phase_04.md` §5) for "clearance query + walkaround" is a per-
`pointermove` operation. Two candidate architectures satisfy the requirement's *shape*; which one
is even achievable is exactly what Phase 2's spike measures.

**Candidate A — client-side obstacle index.** The client already receives full copper geometry at
`BOARD_LOAD` (traces/vias/pads, `docs/architecture/phase_01.md` §6.2-§6.3) and already maintains a
spatial grid for hit-testing (§4.3 there). Extending that grid — or a parallel one, built the same
way — to answer "what's near this point, on this layer, right now" client-side means the
≤8ms budget only has to cover local computation, no network round trip. This is the same shape of
design Phase 1 already committed to for hit-testing and grid-snap (both explicitly client-side,
architecture §4.3-§4.4), for the same reason: a per-frame or per-pointer-move operation cannot
tolerate network latency. **The obstacle index would need net-class rules and the resolved rule
subset (OQ-6) available client-side too**, not just geometry — a new, larger payload surface than
Phase 1 ever sent.

**Candidate B — server-side query.** The server is the authoritative source of board state and
already validates every mutation before applying it (architecture §5.5) — routing the clearance
query through the server keeps rule evaluation in one place, never duplicated client-side. The cost
is a full round trip per query at pointer-move rate, which for any real user (not on localhost)
plausibly cannot fit an 8ms p99 budget at all, only a same-machine latency floor could.

**Why this isn't decided here:** picking between these without a real number is exactly the kind of
guess this project's culture exists to prevent (`docs/history/plan/phase_01.md` §11's framing). Phase 2's
spike measures actual round-trip latency against the `large` board and reports which candidate (or
neither, forcing a D-1 revisit) is viable. Everything else in this document assumes Candidate A
pending that result, because it is architecturally the safer default (no plausible network topology
makes Candidate B's round trip faster than Candidate A's local computation, only cheaper to build) —
but this is a documented assumption to overturn if the spike says otherwise, not a decision.

**Resolved, 2026-08-13** (`docs/history/spikes/phase02_tier2_latency_spike.md`, answering S2-5): Candidate A
confirmed, with large margin — client-side spatial-grid query p99 ≈0.001-0.002ms on real board data
(the `large` corpus board's real footprint bboxes), versus a same-machine server-round-trip floor of
p99 ≈0.9-1.2ms for a comparably-shaped request (both far under the ≤8ms budget on this measurement,
but only Candidate A has zero exposure to real-world network RTT, which a real deployment cannot
avoid the way a same-machine measurement does). The spike's own disclosed limitations still apply
here: no real browser/GPU was available to measure PixiJS/DOM overhead on top of the raw query
algorithm, and no real network hop was measured for Candidate B. Given the margin, this is treated as
decided rather than provisional, but Δ2's payload-cost question below (shipping net-class rules
client-side) remains genuinely unmeasured by this spike and should be checked once that payload
actually exists.

## Δ2. Clearance Rule Representation

Independent of Δ1's client/server question: net classes, per-net overrides, and board setup rules
need an internal representation the obstacle-index query can evaluate quickly, regardless of where
it runs. Proposed shape (algorithm design, not a file-format fact, so more definitively specced
than Δ1): a **rule IR** — each net (or net class) resolves to a flat `{clearance, trace_width,
via_diameter}` tuple at "compile time" (on board load, and again on any rule edit), so the
per-pointer-move query never re-evaluates a rules DSL expression, only looks up a precomputed
value. **Which subset of KiCad's actual custom rules DSL compiles down to this IR is OQ-6, still
open** — but the IR's *shape* doesn't need to wait for that answer, since any reasonable subset
resolves to the same flat per-net tuple.

## Δ3. Walkaround Algorithm

Hull-offset tangent paths: each obstacle (pad, via, existing trace segment) becomes a
clearance-offset boundary (a circle for round pads/vias, an offset polygon for rectangular/custom
pads); the trace head's path around a blocking obstacle is computed as the tangent line(s) from the
current point to that offset boundary, standard visibility-graph pathfinding restricted to the
obstacles actually within the query radius. This is a geometry algorithm, not a KiCad-specific fact
— it can be built and unit-tested against synthetic obstacle layouts the same way
`docs/architecture/phase_01.md` §4.5's chord-flattening geometry (`internal/view/geometry.go`) was:
independent of any real board file, since it's math, not a format detail.

## Δ4. Escape Hatch

A per-session toggle (not a per-trace one): when active, `CREATE_TRACE`/trace-head-movement
mutations that would otherwise be refused by Δ1's obstacle check are permitted, and the resulting
illegal geometry is rendered in a distinct highlight color — following the same pattern Phase 1
already established for "locked" footprints (`bake.ts`'s `KICAD_THEME.locked`, an invented,
not-KiCad-sourced color chosen only to read as a warning): a new `KICAD_THEME.clearanceViolation`
(or similar) color, not sourced from real KiCad theme data since this is the platform's own
affordance, not a KiCad one.

## Δ5. Object Lifecycle Protocol — No Changes

Trace-head movement during tier-2 routing still resolves to the same `CREATE_TRACE`/`EDIT_OBJECT`
actions Phase 2 introduced (`docs/architecture/phase_02.md` Δ1) — live clearance checking changes
*when* a mutation is validated (continuously, client-side, during the gesture) but not *what*
mutation is eventually sent on `pointerup` (still one mutation per gesture, Phase 1 architecture
§6.4's granularity rule, unchanged).

## Open Questions Introduced By This Document

Canonical tracking lives in `docs/history/plan/phase_04.md` §6.

| ID | Question | Blocks |
| --- | --- | --- |
| — (Δ1) | Client-side or server-side obstacle index? | **Resolved: client-side (Candidate A).** |
| OQ-6 (plan) | Which subset of KiCad's rules DSL? | **Still open** — a real product decision, not resolved by the latency spike. Blocks Δ2's IR compilation step. |
