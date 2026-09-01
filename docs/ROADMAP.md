# Roadmap

**Project:** AI-Native PCB Engineering Platform

**Status:** Living document. Update whenever a phase boundary, sequencing decision, or exit gate
changes — this file is the map; each phase's own plan/architecture pair is the territory.

## Positioning

The product's actual competitor is **Flux.ai**, not KiCad or EasyEDA. KiCad-feature-parity is
explicitly not the goal (see each phase's Non-Goals). The target user is an experienced PCB
designer — someone who already knows how to design a board in a desktop tool — being asked to
believe a browser tool can be faster, more predictable, and no worse a place to keep their design
data. Every phase below is evaluated against "does this help that person choose this over Flux,"
not against KiCad completeness.

Three claims, inherited from Phase 1 and extended, in priority order:

1. **Your file is yours.** Every project is a real KiCad project on disk, byte-exact round-trip,
   openable in desktop KiCad, no lock-in.
2. **It is fast.** Numeric performance gates, enforced in CI — the same discipline as Phase 1's
   §4.6/§10.3, extended per phase.
3. **It is predictable.** Nothing changes your board that you did not ask for.

## Document structure

Each phase has two documents:

* `docs/architecture/phase_0N.md` — **mechanism.** Data structures, protocols, algorithms,
  component boundaries. Written as a **delta** against the previous phase's architecture — it does
  not repeat what didn't change. Genuinely undecided design questions are marked open, not guessed.
* `docs/plan/phase_0N.md` — **goals and requirements.** Purpose, success criteria, decisions
  already taken, functional/non-functional requirements, risks, open questions, exit gate. Each
  plan document is self-contained (not a delta) — it should be readable on its own.

To understand phase N's full current architecture, read phase_01 through phase_N in order; each
later document assumes everything before it.

**`docs/architecture.md`** is a third document, at a different scope: a whole-system synthesis
across phases, including the proposed overlay/AI-substrate design that doesn't belong to any single
phase. It does not replace the per-phase documents above — where it disagrees with a phase document
about what's actually built, the phase document is correct. Read it for the cross-cutting picture;
read the phase pair above for the cited, per-mechanism detail.

## Phases

| Phase | Name | Status | Plan | Architecture |
| --- | --- | --- | --- | --- |
| 1 | Ingestion & Placement Editing MVP | **Done** | [plan](plan/phase_01.md) | [architecture](architecture/phase_01.md) |
| 2 | Platform Foundations & PCB Core Editor | **Implemented** (both end-of-phase spikes reported 2026-08-13; a handful of disclosed, non-blocking gaps remain) | [plan](plan/phase_02.md) | [architecture](architecture/phase_02.md) |
| 3 | Schematic Editor | **Built, 2026-08-30 – 2026-09-01; own exit gate not yet formally exercised** (S3-5 usability check never run; R-SCH-8/R-LIB-8 disclosed not-built; sync is forward-instantiation only — see plan doc's status line) | [plan](plan/phase_03.md) | [architecture](architecture/phase_03.md) |
| 4 | Live DRC & Tier-2 Routing | Planned, not started; **unblocked** — the tier-2 latency spike (Phase 2 §8) reported 2026-08-13 and resolved this phase's single load-bearing open question (client-side obstacle index) | [plan](plan/phase_04.md) | [architecture](architecture/phase_04.md) |
| 5 | Manufacturing Output & Sourcing | Planned, not formally started as a phase; **R-MFG-1's full manufacturing export (Gerbers, drill, pick-and-place, BOM, fabrication drawing, pre-flight readiness gates, "Generate package") already shipped out of sequence** (2026-09-01 – 2026-09-02) — distributor pricing/sourcing (R-MFG-2) remains blocked on an open legal question — see plan doc's status line | [plan](plan/phase_05.md) | [architecture](architecture/phase_05.md) |

Phases 2 through 5 together form one product arc: a browser-native EDA tool that an experienced
PCB designer could actually finish a real board in, end to end, and would consider testable against
Flux by the end of Phase 5. They are sequenced by risk retirement, not by visible-progress order —
see each plan document's own Risks section for why.

### Work built outside the documented phase sequence

Recorded here, 2026-09-01, so it isn't lost or mistaken for phase-scoped work it wasn't planned as:

- **A UI redesign** ("coppertop": design tokens, a theme toggle, restyled auth/dashboard/PCB-editor/
  schematic-editor screens, a global command palette wired to real Save/Undo/Redo/DRC/ERC/netlist
  actions, connectivity-aware ratsnest, adaptive grid spacing). Visual/UX work with no requirement ID
  in any phase document — none currently owns "UI design system" as a tracked concern, so this landed
  without updating any plan/architecture doc until now.
- **Manufacturing export** (`backend/cmd/server/manufacturing_export.go`/`manufacturing_readiness.go`,
  wired to real frontend downloads) — genuinely Phase 5 scope (R-MFG-1), built ahead of Phase 5
  starting. Gerbers/drill shipped 2026-09-01; pick-and-place, BOM, fabrication drawing, a real 5-gate
  pre-flight readiness check, and a combined "Generate package" download shipped 2026-09-02, each
  verified against real kicad-cli output and real-browser-tested end to end (see
  `tmp/planning/architecture_and_ai_feature_build_checklist.md` Track 2). Not a contradiction with
  this document, just out of sequence — see `docs/plan/phase_05.md`'s status line.
- **Cross-platform PCB import** (`backend/internal/convert`, `POST /api/projects/import`) — real,
  Docker/`pcbnew`-based import, verified end-to-end against a real sourced EasyEDA fixture, with a
  fidelity report. **This has no home in any current phase document**, and its own code comments cite
  an uncommitted planning file (`tmp/planning/MVP_ROADMAP_V2.md`) as its actual origin, not anything
  under `docs/plan/`. Worse: it directly contradicts this very document's "Deferred beyond this arc"
  list below, which names multi-EDA import as explicitly out of scope for the whole arc. Flagged
  plainly rather than quietly resolved one way: either that Deferred-list entry is wrong and should be
  narrowed (e.g. to schematic import, which genuinely wasn't built), or this was scope creep against
  this document's own stated boundary. **Owner: Product — decide which, then update this document.**

**Deferred beyond this arc** (tracked so they're not silently lost, not because they're unimportant):
back-annotation (PCB → schematic), user-uploaded and git-backed libraries, interactive length
matching and differential-pair routing, push-and-shove routing (out entirely — GPLv3 licensing on
KiCad's own implementation, see `docs/plan/phase_04.md`'s D-2), 3D/mechanical fit, SPICE simulation,
multi-EDA import **(see "Work built outside the documented phase sequence" above — PCB import from
EasyEDA now contradicts this line)**, real-time collaborative editing, team accounts.

## Beyond this arc: the overlay/AI-substrate design (`docs/architecture.md`)

This section used to say only: "a canonical, database-backed engineering graph... and an AI
control-plane/orchestration layer on top of it. Revisit numbering once Phases 2-5 are underway." That
was a placeholder from Phase 1's original single-file roadmap, vague enough that it's not clear it
even describes the same thing as what's below — **flagged here rather than silently treated as the
same design**: `docs/architecture.md` Parts II-X is a real, detailed design (a base+overlay data
model replacing `session_commands`' total order, AI agents as branch writers over that overlay, and
an evidence-gated CRDT swap for real-time collaboration), written and reviewed since that placeholder
was drafted. **Owner: Product/Architecture — confirm whether this replaces the old "engineering
graph" framing outright, or whether that was actually a separate, still-intended piece of scope**;
this document does not resolve that unilaterally.

What is settled, per `docs/architecture.md` Part VIII, is the build order for the design as drafted:

| Step | What | Depends on | Status |
| --- | --- | --- | --- |
| 1 | **Corpus expansion** — a few hundred real KiCad boards and EasyEDA projects, in CI | — | Not started. The single highest-leverage item outstanding across the whole project (`docs/architecture.md` Part I §1.5, Part XI) — every "verified against real data" claim in this codebase rests on 3 boards. |
| 2 | **Formatting-determinism spike** (`docs/architecture.md` Part IX) — validates or kills the design's one load-bearing assumption (generated whitespace is a pure function of converged state) in about a day | 1 | Not started. |
| 3 | **Overlay refactor** — `session_commands`'s total order generalized to base+overlay, no user-visible change | 2 (pass) | Not started. |
| 4 | **AI as branch writer** — agent proposals as a second overlay, verified by real DRC, reviewed as a diff | 3 | Not started. |
| 5 | **CRDT swap** for real-time collaboration | 4, **and evidence that single-writer is blocking real adoption — not a date** | Not started. Gated on evidence, same discipline as this document's own risk-retirement sequencing for Phases 2-5. |

**Not yet given a phase number**, deliberately — assigning one is a real product/sequencing decision
this document shouldn't make unilaterally, the same reasoning `docs/plan/phase_03.md`'s OQ-2 flagged
for a different, smaller-scope decision that got made without going through this process. **What is
observable without a decision either way**: steps 1 and 2 above have no dependency on Phase 4 or
Phase 5 and could start in parallel with either — see "Sequencing rationale" below.

## Arc-wide risks and open questions

Not specific to one phase — cross-cutting, and easy to lose track of inside a per-phase document.

| ID | Item | Why it matters | Status |
| --- | --- | --- | --- |
| RK-6 | **Scope creep from "as close to KiCad as we can."** Unfalsifiable by construction; it will absorb whatever time exists. | Every phase document's own success criteria are the definition of done for that phase. KiCad parity is a tiebreaker between two designs, never a requirement on its own — if a requirement can only be justified by "KiCad has it," that's a reason to question the requirement, not a reason to build it. | Ongoing discipline, not a one-time decision. |
| RK-7 | **Positioning conflict with a future data flywheel.** "Your file is yours" (`docs/ROADMAP.md`'s Positioning) is the moat; training on user designs pulls against it. | A data-usage policy decided quietly, after the ownership promise is already public, is the kind of reversal that damages trust disproportionately to its actual scope. | **Open. Decide the data policy before the ownership promise is made publicly**, not after. Owner: Product. |
| OQ-8 | Does the pricing/business model assume conversion of existing KiCad users, who are self-selected for having chosen a free tool? If so, what is actually being sold beyond convenience? | Business viability, not engineering — but it should inform which phase's usability gates (S3-5, S4-2) get the most scrutiny, since "convenience" is exactly what those gates measure. | **Open.** Owner: Product. |
| RK-8 | **The real-file corpus is three boards** (`small`/`medium`/`large`), and nearly every "verified against real data" claim across every phase document rests on them. Real user boards will not resemble these three, and several disclosed gaps are justified only by "absent from both corpus boards." | The overlay/AI-substrate design (`docs/architecture.md` Part VIII step 1) is explicitly gated on fixing this first, but the exposure isn't limited to that design — any phase's "verified" claim is only as strong as this corpus. | **Open, and the cheapest top risk in the system to fix** (`docs/architecture.md` Part I §1.5, Part XI). Not started. |

## Sequencing rationale (why 2 → 3 → 4 → 5, not some other order)

- **Phase 2 before everything else**: it retires the single largest architectural risk (a generic
  object create/delete/edit protocol, replacing Phase 1's three fixed mutations) on the file format
  the codebase already understands (`.kicad_pcb`), rather than taking on that risk and a new file
  format (`.kicad_sch`) simultaneously. It also stands up the `kicad-cli` sandbox, which every later
  phase depends on.
- **Phase 2 ends with two spikes, not full builds**: a real `.kicad_sch` parse/render spike, and a
  tier-2 clearance-query latency spike that specifically answers *where the query runs* (client or
  server) before Phase 4 is estimated. Both are cheap relative to guessing wrong and discovering it
  after a phase's full build.
- **Phase 3 (schematic) before Phase 4 (live DRC)**: a complete from-scratch workflow (design →
  layout → export) is a more convincing "this is a real tool" demonstration to an expert tester than
  an isolated, polished routing feature bolted onto an incomplete workflow. This was a close call —
  see `docs/plan/phase_04.md`'s risk notes for the alternative ordering and what would flip it.
- **Phase 5 last**: manufacturing output is only meaningful once a board can actually be finished.
- **The overlay/AI-substrate design's early steps don't wait for Phase 4/5.** Corpus expansion and
  the formatting-determinism spike (`docs/architecture.md` Part VIII, steps 1-2) touch
  `internal/kicad`'s serializer and the existing `session_commands` log, not tier-2 routing or
  manufacturing export — there is no dependency forcing them to wait behind Phases 4-5, unlike the
  strict 2→3→4→5 chain above. Whether to actually run them in parallel is a resourcing decision, not
  an architectural constraint; recorded here so "wait until Phase 5 is done" isn't assumed by default
  when it doesn't have to be.
