# Roadmap

**Project:** AI-Native PCB Engineering Platform

**Status:** Living document. Update whenever a phase boundary, sequencing decision, or exit gate
changes — this file is the map; each phase's own plan document is the territory.

**2026-09-09 restructure note:** this file was rewritten from scratch. The previous phase sequence
(1-5) was set at project start and had drifted badly from reality — features got expanded or cut,
whole chunks of real work (a full UI redesign, most of manufacturing export) shipped with no phase
ever claiming them, and the old `docs/architecture/phase_0N.md` delta-doc structure no longer matched
how the system is actually built. Rather than patch that drift again, every phase below reflects what
was **actually built and in what order**, not what was originally planned. The old architecture
phase-delta docs are preserved untouched in `docs/history/architecture/` as a historical record of
what was believed at the time; nothing reads them going forward. See `tmp/planning/
feature_scope_by_phase.md` for the companion feature-level (not phase-level) view of the same
ground truth.

## Positioning

The product's actual competitor is **Flux.ai**, not KiCad or EasyEDA. KiCad-feature-parity is
explicitly not the goal (see each phase's Non-Goals). The target user is an experienced PCB
designer — someone who already knows how to design a board in a desktop tool — being asked to
believe a browser tool can be faster, more predictable, and no worse a place to keep their design
data. Every phase below is evaluated against "does this help that person choose this over Flux,"
not against KiCad completeness.

Three claims, inherited from the earliest planning and extended, in priority order:

1. **Your file is yours.** Every project is a real KiCad project on disk, byte-exact round-trip,
   openable in desktop KiCad, no lock-in.
2. **It is fast.** Numeric performance gates, enforced in CI.
3. **It is predictable.** Nothing changes your board that you did not ask for.

The three things this product is actually being sold on, per the 2026-08-27 MVP scoping: **AI
assistance** and **cross-platform interoperability** (import from other tools, no lock-in) outrank
raw editor feature breadth. That priority ordering is unchanged, but **2026-09-16: Product decided
Phase 7 (Live DRC & Tier-2 Routing) will now be built before Phase 6 (AI-Assisted Design)** — a
sequencing call, not a re-ranking of the pitches themselves; see Sequencing rationale below.

## Document structure

- **`docs/architecture.md`** — the single current-state architecture overview: what the system
  actually is today, described once, not as a set of phase deltas. Includes the proposed AI/overlay
  design as a clearly-marked *proposed, not built* section (Phase 6 depends on it).
- **`docs/architecture/*.md`** — topical deep-dive subdocs, one per system area with enough real
  depth to deserve its own document (kicad format/parsing, session/protocol, storage/revisions,
  schematic editor, manufacturing/batch tooling, frontend rendering/UI). Read the overview first;
  these are "for depth on X," not a second copy of the overview.
- **`docs/history/architecture/phase_0N.md`** — frozen, superseded. Do not update; do not cite as
  current. Kept only so "what did we think before we knew better" is answerable.
- **`docs/history/plan/phase_0N.md`** — one per phase below, **self-contained**. For a completed phase, this
  is an as-built record (what the phase actually is, as shipped), not a snapshot of original intent.
  For a planned phase, it's a forward-looking plan (goals, requirements, success criteria, open
  questions, exit gate) same as before.
- **`docs/history/spikes/*.md`** — one-off spike reports, unchanged by this restructure; they're dated
  findings, not living docs.

## Phases

| Phase | Name | Status | Plan |
| --- | --- | --- | --- |
| 1 | Ingestion & Placement Editing MVP | **Done** | [plan](plan/phase_01.md) |
| 2 | Platform Foundations & PCB Core Editor | **Done** | [plan](plan/phase_02.md) |
| 3 | Schematic Editor | **Done** — own usability exit gate (S3-5) never formally run; see plan doc | [plan](plan/phase_03.md) |
| 4 | UI/UX Redesign ("coppertop") | **Done** | [plan](plan/phase_04.md) |
| 5 | Manufacturing Output | **Done** | [plan](plan/phase_05.md) |
| 6 | AI-Assisted Design | **In progress, not exit-gated; developed on the long-lived branch `feat/ai-assistant`, not on `main`** (2026-10-24). R-AI-1 (corpus) partly done, R-AI-2 (formatting spike) passed 2026-09-02, R-AI-3 (overlay dual-write) done and corpus-verified 2026-09-10; R-AI-4/R-AI-5 not started. Pre-Phase-6 housekeeping: [findings](spikes/pre_phase_6_findings.md). One of the product's two main pitches; no technical dependency on Phase 7 | [plan](plan/phase_06.md) |
| 7 | Live DRC & Tier-2 Routing | **In progress, not exit-gated** — the tier-2 latency spike (2026-08-13) reports favorably; snap-to-pad, net inheritance and live clearance checking shipped 2026-09-16; hard-refuse/walkaround (R-PCB-12) and the escape hatch (R-PCB-13) not built; S7-1..S7-3 not run | [plan](plan/phase_07.md) |
| 8 | Sourcing & Distributor Integration | **Planned, not started** — blocked on an open legal/ToS question (which distributor API), not engineering | [plan](plan/phase_08.md) |

Phases 1-5 are recorded in the order they actually shipped, not a re-derived "ideal" order — several
of them (4 and 5 especially) were built ahead of what the original plan called for, and this
restructure's whole point is to stop hiding that. Phases 6-8 are genuinely not started and are
sequenced by product priority (AI and sourcing are both real pitches; routing polish is real but not
one of the three headline claims above) tempered by dependency reality (see each plan doc's own
Depends-on line).

## Arc-wide risks and open questions

Not specific to one phase — cross-cutting, easy to lose track of inside a per-phase document.

| ID | Item | Why it matters | Status |
| --- | --- | --- | --- |
| RK-6 | **Scope creep from "as close to KiCad as we can."** Unfalsifiable by construction; it will absorb whatever time exists. | Every phase document's own success criteria are the definition of done for that phase. KiCad parity is a tiebreaker between two designs, never a requirement on its own. | Ongoing discipline, not a one-time decision. |
| RK-7 | **Positioning conflict with a future data flywheel.** "Your file is yours" is the moat; training on user designs pulls against it. | A data-usage policy decided quietly, after the ownership promise is already public, is the kind of reversal that damages trust disproportionately to its actual scope. | **Open. Decide the data policy before the ownership promise is made publicly**, not after. Owner: Product. |
| RK-8 | **The real-file corpus is 76 files, not the "three boards" earlier drafts of this row claimed** — corrected 2026-09-09 after directly listing `backend/testdata/`: 34 real `.kicad_pcb` (`small`/`medium`/`large`/`small_v10` plus 30 more from a 2026-09-01 "Track 0" sourcing pass, commit `dcb101d`), 29 real `.kicad_sch`, and EasyEDA + Altium (schematic/PCB) import fixtures — still well short of Phase 6's "a few hundred" target, and this row itself had drifted from the corpus's real size, the exact failure mode this arc's restructure was meant to catch. Correctness tests against it (T-1, the schematic round-trip test) are real and already CI-skip-by-design since the corpus is gitignored for size (`internal/kicad/roundtrip_test.go`'s own `CI` env-var check) — a dev's local `make verify` already exercises the full on-disk corpus; there is no dedicated periodic/cron job beyond that today, by explicit choice (2026-09-09). | Phase 6 (AI-Assisted Design) is explicitly gated on growing this further — 76 real files is real progress but still not enough for Part IX's indistinguishability criterion or for "verified against real data" to mean much across hundreds of boards' worth of variety. | **Open, partially addressed.** 76 real files sourced; growing toward "a few hundred" is Phase 6's own step 1 (R-AI-1), in progress as of 2026-09-09. |
| OQ-8 | Does the pricing/business model assume conversion of existing KiCad users, who are self-selected for having chosen a free tool? If so, what is actually being sold beyond convenience? | Business viability, not engineering — but informs which phase's usability gates get the most scrutiny. | **Open.** Owner: Product. |
| — | **Cross-platform (EasyEDA) PCB import shipped inside Phase 2 despite an earlier planning document naming multi-EDA import as out of scope for the whole arc.** | Either that earlier scope call was wrong and should be retired, or this was scope creep that happened to land well — this restructure gives it a home (Phase 2) without resolving which. | **Open.** Owner: Product. See `plan/phase_02.md`. |

## Sequencing rationale

- **Phases 1-3 before everything else, in that order**: placement editing before object creation
  before a second file format (`.kicad_sch`) — each retires a real risk on top of the previous one
  rather than compounding new risks together.
- **Phase 4 (UI/UX) and Phase 5 (Manufacturing Output) both landed ahead of any phase formally
  claiming them**, once Phases 1-3 gave the product something worth making presentable and worth
  finishing a board with. Recorded here in actual shipped order, not reordered to look more planned
  than it was.
- **2026-09-16 reorder: Phase 7 (Live DRC & Tier-2 Routing) now builds before Phase 6 (AI-Assisted
  Design)**, superseding the original "Phase 6 is next, not last" call below. This is a Product
  sequencing decision, not a discovery of a technical dependency — Phase 6's own prerequisite chain
  (corpus expansion, a formatting-determinism spike, an overlay refactor, then AI as a branch writer)
  still has no technical dependency on Phase 7. Original rationale, kept for the record: Phase 6 is
  one of the two claims (alongside cross-platform import, already substantially shipped in Phase 2)
  the product is actually being sold on — see Positioning above — which is why it had been sequenced
  ahead of routing polish in the first place.
- **2026-10-24 refinement of the reorder above:** Phase 6 now proceeds in parallel on the long-lived branch
  `feat/ai-assistant` (not merged to `main` until its merge gate passes). Phase 7's live-DRC work is completed when the
  agent actually needs it as its inner verification loop, then Phase 6 resumes. Until then Phase 6 relies on real
  `kicad-cli` DRC alone.
- **Phase 7 (Live DRC & Tier-2 Routing) before Phase 8 (Sourcing)**: unchanged by the reorder above.
  Routing is real, both a differentiator and this arc's load-bearing latency risk (its own plan doc's
  RK-3); sourcing is comparatively low-risk API integration blocked on a legal decision, not a
  technical one, so there's no cost to it landing last.
- **Real multi-user collaboration (CRDTs, concurrent editing) has no phase number at all**, on
  purpose — `docs/architecture.md`'s Part V treats it as gated on evidence that single-writer is
  actually blocking adoption, not a date. Assigning it a phase now would misrepresent it as scheduled
  work.

## Deferred beyond this arc

Tracked so they're not silently lost, not because they're unimportant: back-annotation (PCB →
schematic), user-uploaded and git-backed libraries, interactive length matching and differential-pair
routing, push-and-shove routing (out entirely — GPLv3 licensing on KiCad's own implementation, see
`plan/phase_07.md`'s D-2), 3D/mechanical fit, SPICE simulation, additional EDA import/export beyond
KiCad and EasyEDA (Altium, Eagle, PADS, Allegro), real-time collaborative editing, team accounts.
