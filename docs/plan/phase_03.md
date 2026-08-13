# Phase 3 Plan — Schematic Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 3 Plan (the *what* and *why*)

**Version:** v0.1.0 (draft for review)

**Status:** Planned. Not started. **Sizing is explicitly gated on Phase 2's `.kicad_sch` spike**
(`docs/plan/phase_02.md` §8) — the estimate below is provisional until that spike reports.

**Depends on:** Phase 2 (`docs/plan/phase_02.md`), complete — specifically the object lifecycle
protocol (Δ1) and the schematic-format spike's findings.

---

## 1. Purpose

A second full editor, for a second full file format. This is the phase that makes S3-1 — a board
designed from scratch, schematic through layout — possible for the first time. It is also, per
RK-1 below, the single most likely source of a schedule overrun in the entire multi-phase arc, and
this document is written with that risk foregrounded rather than glossed over.

`.kicad_sch` shares Phase 1's s-expression grammar — the lexer and lossless tree
(`docs/architecture/phase_01.md` §5.2) are a real, direct dividend, not a rewrite. What is genuinely
new is the *schema*: symbol library referencing, hierarchical sheet UUID-paths, netlist semantics —
none of which Phase 2's spike would have fully explored (it targets "render one file faithfully,"
not "implement every schema wrinkle"), so treat the estimate in §9 as a floor, not a ceiling.

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| **S3-1** | A user creates a project from nothing, draws a schematic (symbols, wires, junctions, labels, power symbols), annotates it, generates a netlist, syncs it to a new PCB, places components, and routes tier-1 traces — entirely in the browser, without touching desktop KiCad. (Manufacturing export is Phase 5 — this criterion stops at a routed, unexported board.) |
| **S3-2** | Netlist generation matches `kicad-cli`'s own netlist output for the same schematic, verified by diffing against a real invocation, not by inspection. |
| **S3-3** | Byte-exact round-trip (Phase 1 T-1/T-2/T-3) extends to `.kicad_sch` on a real corpus of schematic files. Blocking. |
| **S3-4** | Update-PCB-from-schematic, run against an existing imported project, produces a diff containing *only* the user's intended changes (new footprints added, net assignments updated, removed parts flagged) — not a full board rewrite. |
| **S3-5** | A user who already knows KiCad completes a small schematic (10-15 symbols, a handful of nets) in a timed session without external help. Target: n≥5, ≥4 succeed. This is a scaled-down instance of the arc-wide usability gate (`docs/ROADMAP.md`), run here — deliberately not deferred to the very end — because a usability failure in the schematic editor is cheaper to fix now than after Phase 4/5 are also built on top of it. |

## 3. Decisions Already Taken

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-3** | **Schematic → PCB sync is one-way in this phase.** Back-annotation (PCB layout changes flowing back to the schematic) is deferred past this arc (`docs/ROADMAP.md`). | Matches KiCad's own primary flow; users already have the mental model, and back-annotation's UUID-matching edge cases are a distraction from S3-1. |

## 4. Functional Requirements

### 4.1 Schematic Editing (R-SCH)

- **R-SCH-1** Symbol placement from library, with search.
- **R-SCH-2** Wires, buses, junctions, labels (local/global/hierarchical), power symbols, no-connect flags.
- **R-SCH-3** Symbol field editing (reference, value, footprint, datasheet, custom).
- **R-SCH-4** Automatic and manual annotation (reference designator assignment).
- **R-SCH-5** ERC with results linked to schematic locations, via the `kicad-cli` batch-tooling boundary established in Phase 2 (`docs/architecture/phase_02.md` Δ3), extended to an ERC operation.
- **R-SCH-6** Netlist generation matching KiCad's own output for the same schematic (S3-2).
- **R-SCH-7** Update-PCB-from-schematic, with a reviewable change preview before it is applied — not a silent overwrite.
- **R-SCH-8** Multi-sheet hierarchy. *Deferrable if OQ-2 resolves toward single-sheet-is-enough — see §6.*

### 4.2 Libraries (R-LIB), symbol scope

Continues the ID sequence from Phase 2's footprint-scoped R-LIB-1..4.

- **R-LIB-5** Platform-hosted symbol libraries, seeded from KiCad's standard libraries, versioned and pinned.
- **R-LIB-6** Search across symbols by name, keyword, and field.
- **R-LIB-7** Symbol ↔ footprint association, with a footprint chooser (draws on Phase 2's footprint library, R-LIB-1).
- **R-LIB-8** Per-project local symbol library, so a project remains self-contained and portable.
- **R-LIB-9** Missing-symbol state is handled visibly and non-destructively — the project still opens, the gap is shown, nothing is silently substituted.

## 5. Non-Functional Requirements

| Metric | Target |
| --- | --- |
| Schematic sheet open, 200 symbols | ≤ 1.0s |
| Netlist generation, medium schematic | ≤ 2.0s |
| Update-PCB-from-schematic, medium board | ≤ 5.0s |

Data safety and security requirements are unchanged from Phase 2 (`docs/plan/phase_02.md` §7.2-7.3), extended to `.kicad_sch`.

## 6. Risks and Open Questions

| ID | Item | Why it matters | Mitigation / Status |
| --- | --- | --- | --- |
| **RK-1** | **The schematic editor is underestimated.** It looks tractable and is a second full editor with its own format, grammar, and higher text-fidelity bar than the PCB side. | Most likely source of a year-long overrun in the whole arc. | Phase 2's spike (`docs/plan/phase_02.md` §8) is the direct mitigation — this phase is not estimated in detail until that spike reports with real evidence. If the spike finds the schema materially harder than the grammar reuse suggests, revisit whether this phase should itself be split before implementation starts, rather than discovering that mid-phase. |
| RK-2 (partial) | **Library management complexity**, symbol side. Every EDA tool accumulates its worst complexity here. | Symbol↔footprint association, variants, and multi-source resolution are exactly where scope creeps. | Ship hosted-and-pinned only (R-LIB-5..9). Resist variants and multi-source resolution until past this arc (`docs/ROADMAP.md`'s deferred list). |
| OQ-2 | Is multi-sheet hierarchy required, or is single-sheet enough for the target user and board size (`docs/ROADMAP.md`'s ~500-component/4-layer ceiling — held loosely, see Phase 1's own note on not over-indexing gates on an unvalidated number)? | Blocks R-SCH-8 and this phase's estimate. | **Open.** Owner: Product. Answer before this phase's detailed estimate is finalized, since it's a real scope swing, not a detail. |
| OQ-7 | Are hosted KiCad standard libraries (both footprint, from Phase 2, and symbol, this phase) redistributable under their license terms as part of a commercial SaaS? | Blocks R-LIB-5 outright if the answer is no. | **Open. Legal question, not engineering.** Answer before this phase's library work starts — this is the one item on this list that isn't reversible after the fact if it's shipped and turns out wrong. |
| OQ-4 (revisited) | Does `kicad-cli`'s ERC JSON report (R-SCH-5) carry object UUIDs the same way its DRC report does (Phase 2's OQ-4)? | Blocks R-SCH-5's location-linking. | **Open.** Verify alongside Phase 2's DRC check — likely the same answer, but confirm rather than assume, since ERC and DRC are different `kicad-cli` subcommands. |
| OQ-12 *(new — see `docs/architecture/phase_03.md` Δ2)* | How does a schematic symbol instance resolve to its library definition — live `sym-lib-table` lookup, an embedded `lib_symbols` cache, or both, and which is authoritative if they disagree? | Blocks symbol rendering and R-LIB-7. | **Open.** Owner: Backend. Resolve against a real exported `.kicad_sch` as part of, or immediately after, Phase 2's format spike. |
| OQ-13 *(new — see `docs/architecture/phase_03.md` Δ3)* | Netlist generation: delegate to `kicad-cli` or implement in-house (same category of decision as OQ-3)? | Blocks R-SCH-6 and Δ4's update-PCB-from-schematic mechanism. | **Open.** Owner: Backend. Decide once a working `kicad-cli` sandbox exists (Phase 2) and a real latency/cost comparison is possible. |

## 7. Ordering Note (OQ-1, resolved)

The choice of schematic-before-live-DRC (this phase before Phase 4) was genuinely close. Recorded
here so it isn't relitigated by accident: a complete from-scratch workflow (S3-1) is judged a more
convincing "this is a real tool" demonstration to an expert tester than an isolated, polished
routing feature bolted onto an incomplete workflow. The counter-argument — that Phase 4's tier-2
latency gate is the bigger *technical* risk and should be retired first — is addressed instead by
front-loading its *feasibility spike* into Phase 2 (§8 there), so the ordering decision doesn't
have to also carry the risk-retirement burden. If Phase 2's tier-2 spike comes back badly (the ≤8ms
p99 budget is unreachable even client-side), that's a reason to revisit Phase 4's scope (D-1), not a
reason to reorder Phase 3 and 4.

## 8. Explicit Non-Goals (this phase)

- ❌ Back-annotation, PCB → schematic (D-3; deferred beyond this arc).
- ❌ Live/tier-2 DRC or routing (Phase 4).
- ❌ Manufacturing export, BOM, sourcing (Phase 5).
- ❌ SPICE or any circuit simulation.
- ❌ Multi-EDA schematic import.

## 9. Exit Gate

S3-1 is possible: a board designed from scratch, schematic through a routed (tier-1) layout, with
S3-2/S3-3/S3-4 passing and S3-5's usability check run (not necessarily perfect — a documented
result either way). **This gate does not open until Phase 2's schematic-format spike has reported**;
this document's own requirement list should be revisited against that spike's findings before
implementation starts, not treated as final on the strength of this draft alone.
