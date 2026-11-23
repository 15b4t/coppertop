# Phase 5 Plan — Manufacturing Output

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 5 Plan (as-built record)

**Version:** v1.0.0 (rewritten 2026-09-09 as part of the docs restructure — see `docs/history/ROADMAP.md`)

**Status: Done.** Gerber and drill export shipped 2026-09-01; pick-and-place export, BOM export, a
fabrication-drawing PDF, a real pre-flight readiness check, and a combined "Generate package"
download shipped 2026-09-02 (`backend/cmd/server/manufacturing_export.go` /
`manufacturing_readiness.go`, wired to real frontend downloads). Distributor pricing/stock/BOM
part-number scope, originally drafted as part of this same phase, has been **split out to
`plan/phase_08.md`** — it is not built, and bundling it here obscured how complete the export side
actually is.

**Depends on:** the previous plan draft of this document said "Phase 4, complete." That was never
actually true — this shipped while Phase 3 (Schematic Editor) was still being finished and while
Phase 4 (UI/UX Redesign) had barely started, entirely out of the sequence the original plan assumed.
The real dependency is narrower than "Phase 4": manufacturing export only needs a project that can
produce a finished, syntactically valid `.kicad_pcb`/`.kicad_sch` pair — which Phases 1-3 already
provide — plus the `kicad-cli` batch-tooling sandbox (Phase 2, architecture Δ3). Recorded here
honestly rather than quietly dropping the old dependency line, per `docs/history/ROADMAP.md`'s restructure
note.

---

## 1. Purpose

Manufacturing output is where the product's second core claim ("your file is yours, and it's a real
board you can actually get made") stops being a promise and becomes a downloadable artifact. It
turned out not to need the rest of the arc finished first — see Depends-on above — which is why it
shipped early instead of last as originally planned.

## 2. What was built

- **Gerber (RS-274X)** and **Excellon drill (PTH/NPTH)** export, via `kicad-cli`'s own export path
  (the same batch-tooling boundary Phase 2 established, not a reimplementation).
- **Pick-and-place** export.
- **BOM** export (CSV), derived from schematic symbol fields, keyed by symbol UUID.
- **Fabrication-drawing PDF** export.
- **A real pre-flight readiness check**, run before export rather than after. The actual
  `gateResult` struct (`backend/cmd/server/manufacturing_readiness.go`) has **six** gates, not five as
  an earlier internal draft of this document said — corrected here against the real code:
  `DRCClean`, `ERCClean`, `FootprintsAssigned`, `ZonesFilled`, `ZonesDegraded`, `SchematicPCBInSync`.
  Each gate reuses the project's own real DRC/ERC/sync-diff logic rather than a separate
  reimplementation, and the endpoint reports all six in one response even when one gate can't run
  (e.g. no schematic uploaded yet) instead of failing the whole request.
- **"Generate package"**: a combined `.zip` download built from a batch job's output files, sorted by
  name first so the same job produces a byte-identical zip on repeat runs.
- All of the above were verified against **real `kicad-cli` output** and **real-browser-tested end to
  end** (frontend download flow actually exercised, not just the backend handler).

See `docs/architecture/manufacturing-and-batch-tooling.md` for the mechanism (sandbox, version
capability, caching keyed on `(doc_version, export_type)`).

## 3. Decisions carried forward

| ID | Decision | Rationale |
| --- | --- | --- |
| D-5 | BOM and parts sourcing are in scope for this arc (though not this phase — see Phase 8). | Highest perceived-value-to-cost ratio among the original draft scope; kept here as the reason sourcing has a real phase number rather than being cut. |

## 4. What's verified vs. assumed (read before trusting this phase's exit gate)

The original plan drafted three success criteria. Here is what each one actually has behind it today:

| ID | Criterion | Actual status |
| --- | --- | --- |
| S5-2 | Export "opens cleanly in a real fab's DFM checker or viewer, checked against at least one real fab." | **Not actually checked against a real fab.** What's verified is that `kicad-cli`'s own export path produces the files and that they were exercised end-to-end in a real browser — that is evidence the plumbing works, not evidence a real fab's DFM tooling accepts the output. Don't read "real-browser-tested" as satisfying this criterion; it doesn't. |
| S5-3 | The pre-flight check "catches at least one class of real, planted error... before a user would otherwise pay to fabricate it." | **Not independently confirmed** that a planted error (e.g. a missing drill file, an unrouted net) was actually run through the six-gate check and observed to be caught. The gates reuse real DRC/ERC/sync logic, which is good evidence they *would* catch such errors, but "would" is not the same claim as "was tested to." |
| S5-1 | "A board designed entirely in this tool is fabricated by a real vendor and works." | **Never run.** See §5. |

## 5. Exit gate — the real, unclosed one

**S5-1 has never been run: no board designed in this tool has been sent to a real fab and confirmed
working.** This is this phase's actual finish line and it is open. Everything else in this document
describes real, shipped, verified plumbing — but "the plumbing works" and "a real board came back and
worked" are different claims, and this project's own discipline (`CLAUDE.md`'s Definition of Done)
is explicit that code-reading or plausible-sounding infrastructure is not a substitute for running the
real check. Treat this phase as **feature-complete, exit-gate-open** rather than fully closed.

## 6. Non-goals (this phase)

- ❌ Distributor pricing, stock, or lifecycle-status integration (R-MFG-2) — Phase 8.
- ❌ Per-project BOM part-number assignment with alternates (R-MFG-3) — Phase 8.
- ❌ PDF/SVG schematic or PCB export (distinct from the fabrication-drawing PDF above, which is a
  manufacturing artifact, not a general-purpose document export) — not built, no owning phase yet;
  see `tmp/planning/feature_scope_by_phase.md` §17.
