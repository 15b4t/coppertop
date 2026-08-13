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

## Phases

| Phase | Name | Status | Plan | Architecture |
| --- | --- | --- | --- | --- |
| 1 | Ingestion & Placement Editing MVP | **Done** | [plan](plan/phase_01.md) | [architecture](architecture/phase_01.md) |
| 2 | Platform Foundations & PCB Core Editor | Planned | [plan](plan/phase_02.md) | [architecture](architecture/phase_02.md) |
| 3 | Schematic Editor | Planned | [plan](plan/phase_03.md) | [architecture](architecture/phase_03.md) |
| 4 | Live DRC & Tier-2 Routing | Planned | [plan](plan/phase_04.md) | [architecture](architecture/phase_04.md) |
| 5 | Manufacturing Output & Sourcing | Planned | [plan](plan/phase_05.md) | [architecture](architecture/phase_05.md) |

Phases 2 through 5 together form one product arc: a browser-native EDA tool that an experienced
PCB designer could actually finish a real board in, end to end, and would consider testable against
Flux by the end of Phase 5. They are sequenced by risk retirement, not by visible-progress order —
see each plan document's own Risks section for why.

**Deferred beyond this arc** (tracked so they're not silently lost, not because they're unimportant):
back-annotation (PCB → schematic), user-uploaded and git-backed libraries, interactive length
matching and differential-pair routing, push-and-shove routing (out entirely — GPLv3 licensing on
KiCad's own implementation, see `docs/plan/phase_04.md`'s D-2), 3D/mechanical fit, SPICE simulation,
multi-EDA import, real-time collaborative editing, team accounts.

**Beyond this arc**, unchanged from Phase 1's original single-file roadmap appendix and not
re-planned here: a canonical, database-backed engineering graph (was "Phase 3" in the original
single-document roadmap, now pushed later since Phases 2-5 above consumed that numbering), and an
AI control-plane/orchestration layer on top of it. Revisit numbering once Phases 2-5 are underway.

## Arc-wide risks and open questions

Not specific to one phase — cross-cutting, and easy to lose track of inside a per-phase document.

| ID | Item | Why it matters | Status |
| --- | --- | --- | --- |
| RK-6 | **Scope creep from "as close to KiCad as we can."** Unfalsifiable by construction; it will absorb whatever time exists. | Every phase document's own success criteria are the definition of done for that phase. KiCad parity is a tiebreaker between two designs, never a requirement on its own — if a requirement can only be justified by "KiCad has it," that's a reason to question the requirement, not a reason to build it. | Ongoing discipline, not a one-time decision. |
| RK-7 | **Positioning conflict with a future data flywheel.** "Your file is yours" (`docs/ROADMAP.md`'s Positioning) is the moat; training on user designs pulls against it. | A data-usage policy decided quietly, after the ownership promise is already public, is the kind of reversal that damages trust disproportionately to its actual scope. | **Open. Decide the data policy before the ownership promise is made publicly**, not after. Owner: Product. |
| OQ-8 | Does the pricing/business model assume conversion of existing KiCad users, who are self-selected for having chosen a free tool? If so, what is actually being sold beyond convenience? | Business viability, not engineering — but it should inform which phase's usability gates (S3-5, S4-2) get the most scrutiny, since "convenience" is exactly what those gates measure. | **Open.** Owner: Product. |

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
