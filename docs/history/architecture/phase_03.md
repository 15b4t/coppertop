# Phase 3 Architecture — Schematic Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 3 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_02.md`](phase_02.md), which is itself a delta against
[`docs/architecture/phase_01.md`](phase_01.md). Read both first.

**Version:** v0.2.0 (built; retrospectively documented, 2026-09-01)

**Status:** Built, 2026-08-30 through 2026-09-01. The schematic-format spike's grammar-level
prediction (shared s-expression lexer/tree, `docs/history/spikes/phase02_kicad_sch_spike.md`, reported
2026-08-13) held exactly as expected — `internal/kicad` needed one small generalization
(`kicad.ParseAs`, replacing a hardcoded `"kicad_pcb"` root-token check) and no other changes below
the tokenizer/tree level. Every mechanism in this document is now a description of real, shipped
code, not a hypothesis — see each Δ section for file/function citations. Two genuine, disclosed gaps
carry real product risk, not just implementation detail: **R-SCH-8 (multi-sheet hierarchy) was never
built, and OQ-2 (whether it's even required) was never formally answered as a recorded decision**
(`docs/history/plan/phase_03.md` §6); and **Δ4's sync mechanism is forward-instantiation only**, not the full
diff-based sync originally scoped below.

---

## Δ1. `.kicad_sch` Parsing — Built

Confirmed exactly as the spike predicted: the s-expression lexer/parser/serializer needed no
schema-specific changes. The one real change needed was generalizing `internal/kicad`'s hardcoded
`"kicad_pcb"` root-token check (the spike's own finding) into `kicad.ParseAs(ctx, src, root)` — used
as `kicad.ParseAs(ctx, src, kicad.RootKiCadSch)` for schematics and `kicad.RootExport` for
netlist-export files (`internal/netlist`). The same generic entry point now serves every
S-expression root KiCad produces, not a schematic-specific carve-out.

Schematic-specific node interpretation lives in `internal/schview` (originally the spike's own
deliverable — it graduated into a real production dependency rather than being thrown away; it's
also reused directly by `internal/symbollib`'s `ParseSymbolDef`) for the read/render side, and
`internal/schsession` for the mutable editing session — the same `internal/view`/`internal/session`
split Phase 2 established for `.kicad_pcb`, mirrored for the new format rather than folded into
Phase 2's own PCB-specific packages.

Round-trip coverage: `internal/schview`'s own corpus round-trip test (`TestParseSourceRoundTrip`, 3
real corpus `.kicad_sch` files) plus per-object-type create/delete round-trip tests in
`internal/schsession`. **Not yet true**: this coverage is not wired into `internal/kicad/roundtrip_test.go`
(T-1) itself, which still only globs `*.kicad_pcb` — so there is no single blocking gate enforcing
S3-3 the way T-1 enforces the equivalent PCB-side guarantee, even though the underlying property is
genuinely tested piecemeal. Closing this gap is small and mechanical (extend the glob, add
`.kicad_sch` corpus files) — flagged as real remaining work, not treated as done by proxy.

## Δ2. Symbol Library Resolution — Resolved: embedded cache is authoritative

**OQ-12 resolved.** The embedded `lib_symbols` cache within a `.kicad_sch` file is authoritative for
both rendering and editing — confirmed directly in code: `internal/symbollib/instantiate.go`'s own
doc comment states "the embedded cache is authoritative, so a schematic must carry its own copy," and
`internal/schsession/structural.go` cites the same decision at the symbol-placement path. **No
`sym-lib-table` lookup was built at all** — a schematic's own embedded cache is the only resolution
mechanism this platform implements, a narrower (and simpler) design than KiCad's own dual-source
model, chosen deliberately rather than by omission. `internal/symbollib` is the hosted, versioned,
pinned symbol library (R-LIB-5/6/9) seeded from real `kicad-symbols` package files
(`internal/symbollib/seed/SOURCES.md`) that a newly-placed symbol's definition is copied from into
the schematic's own embedded cache at placement time.

**R-LIB-8 (per-project local symbol library) is explicitly not built** — `internal/symbollib`'s own
doc comment states this plainly: it would be "a separate storage-layer feature for a later wiring
step." A project's schematic is self-contained via the embedded-cache mechanism above, but there is
no project-local *library* a user can add symbols to independent of the hosted one.

**OQ-7 (legal: are hosted standard libraries redistributable under a commercial SaaS) remains
genuinely open** — this document does not resolve it, and building `internal/symbollib` anyway
mirrors the same sequencing decision Phase 2's D-6 made explicit for footprint libraries
(`docs/history/plan/phase_02.md` D-6: proceed with engineering work now, real legal sign-off before public
launch). That sequencing decision was written down for D-6; it was not separately re-recorded for the
symbol-library case even though the same tradeoff was made again here. Recorded now, retroactively:
legal sign-off for both library types must land before public launch, not before writing more code
against them.

## Δ3. Netlist Generation — Resolved: delegate

**OQ-13 resolved: delegate to `kicad-cli`, not implement in-house.** `internal/netlist`'s own doc
comment states this explicitly: "this package does not generate a netlist itself" — it parses the
output of `kicad-cli sch export netlist --format kicadsexpr`, run through Phase 2's existing
batch-tooling boundary (`docs/architecture/phase_02.md` Δ3, extended with a netlist-export operation
and a real ERC operation, `cmd/server/netlist.go`'s `handleERC`). This makes S3-2 (netlist output
matches `kicad-cli`'s own output) true **by construction**, not by a separate diff test against
`kicad-cli` — there is nothing to diff against, since `kicad-cli` itself produced the output. No
in-house connectivity algorithm (bus unrolling, hierarchical label scoping, power-symbol implicit
nets) was built, and per Δ1 above, none of that algorithmic risk was ever taken on.

A real crash was found and fixed along the way, 2026-09-01: `netlist.Extract` returned a nil
`Components`/`Nets` slice for an empty schematic instead of an empty slice, which serialized as JSON
`null` and crashed the frontend's netlist/ERC panel — fixed by normalizing to `[]Component{}`/
`[]Net{}` before returning (`internal/netlist/netlist.go`, `TestExtractEmptyNetlistNormalizesSlices`).

**OQ-4 (revisited: does the ERC JSON report carry UUIDs the same way DRC's does) is resolved in
practice**: R-SCH-5 (ERC with results linked to schematic locations) is built and shipped
(`cmd/server/netlist.go`'s `handleERC`), which requires exactly this — the same
`on_canvas`/location-linking shape Phase 2's DRC panel already established
(`docs/architecture/phase_02.md`'s DRC panel note) carries over for ERC violations.

## Δ4. Update-PCB-from-Schematic — Built, forward-instantiation only

**Built** (`cmd/server/syncpcb.go`, Phase 3 "Slice 5"): generates a netlist from the current
schematic (Δ3), compares it against the target PCB's current footprint set, and adds a
`CREATE_FOOTPRINT` for every netlist component missing from the board — going through Phase 2's
existing object lifecycle protocol exactly as designed (each addition is a real, undo-capturing
mutation, not a special unaudited path). Reachable directly from the schematic editor via a real
PCB↔schematic navigation link.

**Real, narrower scope than S3-4/R-SCH-7 originally described, disclosed directly in code**:
`syncpcb.go`'s own doc comment states the sync is scoped to a **single sheet, no hierarchy** — the
same decision this document's own Δ2/OQ-2 flags as never formally recorded in
`docs/history/plan/phase_03.md`. More significantly: **reassigning net connections on footprints already
placed on the board is not implemented at all** — sync only ever *adds* new footprints; it never
updates an existing pad's net assignment when the schematic's connectivity for that part changes, and
it does not flag (or remove) a footprint whose corresponding symbol was deleted from the schematic.
S3-4's full criterion ("a diff containing only intended changes — additions, net updates, and
removed-part flags, not a full board rewrite") is only actually met for the addition case; the
net-update and removed-part-flag halves are unbuilt, tracked informally in an uncommitted
`tmp/phase-3/TODO.md`, not in this document's own tracking until now.

**UUID-path matching — resolved for the only case this platform actually built (single-sheet)**:
since R-SCH-8/multi-sheet was never built, the harder question this section originally raised (how a
sheet-instance-UUID path survives a symbol moving between sheets) never had to be answered — matching
by symbol UUID directly is sufficient in a single-sheet document. This is not a resolution of the
original question so much as it becoming moot for the scope actually shipped; it remains open in the
same shape as before if/when R-SCH-8 is ever built.

## Δ5. Object Lifecycle Protocol Extension — Built

`internal/schsession` implements a real, complete second session type (`command.go`, `edit.go`,
`library.go`, `libsymbols.go`, `reference.go`, `replay.go`, `session.go`, `structural.go`) —
deliberately **not** sharing a session/undo-stack/write-lease/command-log with `internal/session`'s
PCB-side one (migration `0007_schematic_session.sql` gives schematic sessions their own command-log
row shape). `CREATE_SYMBOL`, `CREATE_WIRE`, `CREATE_JUNCTION`, `CREATE_LABEL`, `CREATE_NO_CONNECT` are
built, plus `MOVE`/`ROTATE`/`MIRROR`/`EDIT_OBJECT`/`UNDO`/`REDO` over the new schematic WS session —
the full set this section originally proposed, minus one: **`CREATE_BUS` does not exist anywhere in
the codebase** (confirmed by direct search) — bus wires are not a supported schematic object at all,
a real, previously-undisclosed gap in R-SCH-2's "wires, buses, junctions, labels" scope. Auto/manual
reference-designator annotation (R-SCH-4) is built (`internal/schsession/reference.go`'s
`nextReference` for auto-assignment; `EditObject` for manual override).

Node-insertion-order question: not separately re-litigated for schematics — the same "one simple,
self-consistent rule, applied to our own saves" reasoning Phase 2's Δ1 already established
(`docs/architecture/phase_02.md` Δ1) was reused directly rather than re-verified against a real KiCad
schematic save, since Phase 2 already found the underlying question (does it need to match KiCad's own
internal order) doesn't actually matter for R-DAT-3-equivalent guarantees.

## Open Questions Introduced By This Document — resolution status

Canonical tracking lives in `docs/history/plan/phase_03.md` §6.

| ID | Question | Status |
| --- | --- | --- |
| — | How does a schematic symbol instance resolve to its library definition — live table lookup, embedded cache, or both? (Δ2) | **Resolved**: embedded cache only, no live table lookup built. |
| — | Netlist generation: delegate to `kicad-cli` or implement in-house? (Δ3) | **Resolved**: delegate. |
| (existing) OQ-2 | Multi-sheet hierarchy required? | **Never formally resolved as a recorded product decision** — implementation proceeded single-sheet-only anyway (R-SCH-8 not built). See `docs/history/plan/phase_03.md` §6. |

## New gaps found during implementation, not anticipated by this document's original draft

- **`CREATE_BUS` was never built** — bus wires are unsupported, narrowing R-SCH-2's scope silently
  until this rewrite (Δ5).
- **Sync (Δ4) never updates net assignments on already-placed footprints or flags removed parts** —
  only the addition half of R-SCH-7/S3-4 is built.
- **R-LIB-8 (per-project local symbol library) was never built** — disclosed directly in
  `internal/symbollib`'s own doc comment (Δ2).
