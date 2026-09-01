# Phase 3 Plan — Schematic Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 3 Plan (the *what* and *why*)

**Version:** v0.2.0 (built; retrospectively verified against real code, 2026-09-01)

**Status:** Substantially built, 2026-08-30 through 2026-09-01, on top of the format spike's
grammar-reuse finding (`docs/spikes/phase02_kicad_sch_spike.md`, S2-4, reported 2026-08-13).
Schematic capture (R-SCH-1 through R-SCH-4), ERC (R-SCH-5), netlist generation (R-SCH-6, delegated
to `kicad-cli` — see architecture Δ3), forward-instantiation update-PCB-from-schematic (R-SCH-7,
partial — see below), and the hosted symbol library (R-LIB-5/6/7/9) are real, tested, and shipped —
see `docs/architecture/phase_03.md`'s Δ1-Δ5 for exactly what's built and cited.

**This phase's own exit gate (§9) has not been formally exercised, and should not be read as closed
just because the bulk of the requirement list is built**: S3-5 (the 5-user timed usability check) has
never been run; R-SCH-8 (multi-sheet hierarchy) and R-LIB-8 (per-project local symbol library) are
disclosed, real gaps, not built at all; R-SCH-7/S3-4's sync only ever *adds* new footprints —
reassigning nets on already-placed pads, or flagging a removed part, is explicitly deferred
(`cmd/server/syncpcb.go`'s own doc comment); and S3-3's byte-exact round-trip, while genuinely tested
(`internal/schview`'s own corpus round-trip test, plus per-object-type create/delete round-trip tests
in `internal/kicad`/`internal/schsession`), is **not** yet wired into a blocking gate the way T-1
enforces the PCB-side guarantee — `internal/kicad/roundtrip_test.go` still only globs
`*.kicad_pcb`. OQ-2 (multi-sheet: needed or not?) was never formally answered as a recorded product
decision in this document — implementation proceeded on a single-sheet assumption anyway (§6's
updated OQ-2 row). Treat this phase as "built, needs its own closing pass," not "done."

**Depends on:** Phase 2 (`docs/plan/phase_02.md`), complete — specifically the object lifecycle
protocol (Δ1) and the schematic-format spike's findings. Both satisfied.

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
| **RK-1** | **The schematic editor is underestimated.** It looks tractable and is a second full editor with its own format, grammar, and higher text-fidelity bar than the PCB side. | Most likely source of a year-long overrun in the whole arc. | **Built without the split this mitigation anticipated** — full capture, library, netlist/ERC, and forward-instantiation sync were built directly, not staged as "capture first, connectivity later" the format spike recommended. This did not visibly block delivery, but S3-5 (usability) was never run, so whether the result is actually *good*, not just *built*, is still unverified — don't read "shipped fast" as "the risk didn't materialize." |
| RK-2 (partial) | **Library management complexity**, symbol side. Every EDA tool accumulates its worst complexity here. | Symbol↔footprint association, variants, and multi-source resolution are exactly where scope creeps. | **Held as scoped.** Hosted-and-pinned only (R-LIB-5/6/7/9) — built exactly that way, `internal/symbollib`. No variants, no multi-source resolution. R-LIB-8 (per-project local library) was also *not* built, which is more than this mitigation asked for. |
| OQ-2 | Is multi-sheet hierarchy required, or is single-sheet enough for the target user and board size (`docs/ROADMAP.md`'s ~500-component/4-layer ceiling — held loosely, see Phase 1's own note on not over-indexing gates on an unvalidated number)? | Blocks R-SCH-8 and this phase's estimate. | **Never formally resolved as a recorded product decision here — recording that gap now, not papering over it.** Implementation proceeded single-sheet-only regardless (`cmd/server/syncpcb.go`'s own doc comment cites an uncommitted `tmp/phase-3/ROADMAP.md` decision, not this document). R-SCH-8 is not built. **Owner: Product — confirm retroactively whether single-sheet-only is actually the intended answer**, since it was decided without going through this document's own process. |
| OQ-7 | Are hosted KiCad standard libraries (both footprint, from Phase 2, and symbol, this phase) redistributable under their license terms as part of a commercial SaaS? | Blocks R-LIB-5 outright if the answer is no. | **Still genuinely open — and the symbol library was built anyway**, mirroring the same sequencing call Phase 2's D-6 made explicit for footprint libraries (proceed with engineering now, real legal sign-off before public launch). That sequencing decision was written down for D-6; it was not separately re-recorded here even though the same tradeoff was made again for symbols. Recorded now, retroactively: **legal sign-off for both library types must land before public launch**, not before writing more code against them. |
| OQ-4 (revisited) | Does `kicad-cli`'s ERC JSON report (R-SCH-5) carry object UUIDs the same way its DRC report does (Phase 2's OQ-4)? | Blocks R-SCH-5's location-linking. | **Resolved in practice.** R-SCH-5 (ERC with results linked to schematic locations) is built and shipped (`cmd/server/netlist.go`'s `handleERC`), which requires exactly this — the same `on_canvas`/location-linking shape Phase 2's DRC panel already established. |
| OQ-12 *(new — see `docs/architecture/phase_03.md` Δ2)* | How does a schematic symbol instance resolve to its library definition — live `sym-lib-table` lookup, an embedded `lib_symbols` cache, or both, and which is authoritative if they disagree? | Blocks symbol rendering and R-LIB-7. | **Resolved: embedded `lib_symbols` cache only, no `sym-lib-table` lookup built at all** — confirmed directly in `internal/symbollib/instantiate.go` and `internal/schsession/structural.go`. |
| OQ-13 *(new — see `docs/architecture/phase_03.md` Δ3)* | Netlist generation: delegate to `kicad-cli` or implement in-house (same category of decision as OQ-3)? | Blocks R-SCH-6 and Δ4's update-PCB-from-schematic mechanism. | **Resolved: delegate.** `internal/netlist`'s own doc comment states this explicitly — no in-house connectivity algorithm was built. Makes S3-2 true by construction, not by a separate diff test. |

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

**Not yet formally passed, despite most of the requirement list being built.** The schematic-format
spike gating this phase's start (§8 there) reported 2026-08-13
(`docs/spikes/phase02_kicad_sch_spike.md`), and every piece of S3-1's described workflow —
schematic capture, netlist, sync, footprint placement, tier-1 routing — exists and works
individually, but:

- S3-1 has never been exercised as one literal end-to-end run in a single test or verification pass.
- S3-3 is genuinely tested piecemeal (`internal/schview`'s corpus round-trip test,
  `internal/schsession`'s create/delete round-trip tests) but not wired into a single blocking gate
  the way T-1 enforces the equivalent PCB-side guarantee.
- S3-4 only holds for the narrower forward-instantiation scope Δ4 actually built (new footprints
  only — no net-reassignment, no removed-part flagging).
- S3-5's usability check has not been run at all.

Closing this phase properly means: (1) one real end-to-end run of S3-1's exact described flow, (2)
extending `internal/kicad/roundtrip_test.go`'s glob to include a real `.kicad_sch` corpus so S3-3 is
a blocking test, not several passing unit tests that happen to cover the same property piecemeal, (3)
either running S3-5 or explicitly documenting a decision to defer it, and (4) a product decision
recorded here on R-SCH-8/OQ-2, replacing the implicit single-sheet default currently in place.
