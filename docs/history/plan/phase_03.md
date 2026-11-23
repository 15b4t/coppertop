# Phase 3 Plan — Schematic Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 3 Plan (as-built record)

**Version:** v0.3.0 (2026-09-09 restructure: rewritten as an as-built record per `docs/history/ROADMAP.md`'s
new numbering, which is unchanged for this phase — still Phase 3. Mechanism detail that used to live
in `docs/architecture/phase_03.md` now lives in `docs/architecture/schematic-editor.md`; the old file
is frozen, unmodified, at `docs/history/architecture/phase_03.md`.)

**Status: Done, built 2026-08-30 through 2026-09-01.** A second, independent WS session type
(`internal/schsession`) with a real, verified action set: `CREATE_SYMBOL` / `CREATE_WIRE` /
`CREATE_JUNCTION` / `CREATE_LABEL` / `CREATE_NO_CONNECT` for object creation, plus `MOVE_SYMBOL` /
`ROTATE_SYMBOL` / `MIRROR_SYMBOL` / `EDIT_OBJECT` / `DELETE_OBJECT` / `UNDO` / `REDO` (confirmed
directly against `backend/internal/schsession/command.go`, 2026-09-09 — this list is not copied
forward from an earlier draft without checking it still matches). A hosted schematic symbol library
(`internal/symbollib`), real netlist generation and ERC delegated to `kicad-cli` (`internal/netlist`),
update-PCB-from-schematic (`cmd/server/syncpcb.go`), a full authoring frontend (symbol/wire/junction/
label/no-connect placement, undo/redo), and real KiCad 9/10 schematic format support are all real,
shipped, and in production use.

**This phase's own exit gate (§9) has not been formally exercised, and a phase can be "done" as
engineering work while still not having cleared it** — don't read the requirement list being built as
the same thing as the phase being closed:

- **S3-5 (the 5-user timed usability check) has never been run.** This is the single largest open
  item in this phase, full stop.
- **Update-PCB-from-schematic is forward-instantiation only** — the biggest real, disclosed gap in
  the schematic editor, worth stating plainly and up front rather than burying it in a requirements
  table: adding a symbol in the schematic adds a footprint to the PCB. **Deleting a symbol does not
  remove or flag the corresponding footprint, and reassigning a net on an already-placed pad does not
  propagate.** A user who deletes a part in the schematic and re-syncs will find the PCB silently
  still carries it.
- **No bus wiring or bus entries** (`CREATE_BUS` does not exist). R-SCH-2 originally scoped buses in;
  they were not built.
- **No schematic-side text or graphic annotation primitive** — the PCB side has `CREATE_TEXT` /
  `CREATE_GRAPHIC`; the schematic side has neither. Documentation/annotation on a schematic sheet
  itself isn't possible today, only on symbol fields.
- **R-SCH-8 (multi-sheet hierarchy) and R-LIB-8 (per-project local symbol library) are not built at
  all.**
- **S3-3's byte-exact round-trip is tested piecemeal, not wired into a blocking gate.** Real coverage
  exists (`internal/schview`'s corpus round-trip test, per-object-type create/delete round-trip tests
  in `internal/kicad`/`internal/schsession`), but `internal/kicad/roundtrip_test.go` still only globs
  `*.kicad_pcb` — there is no T-1-equivalent blocking gate for `.kicad_sch` the way there is for the
  PCB format.

**Depends on:** Phase 2 (`docs/history/plan/phase_02.md`), complete — specifically the object lifecycle
protocol and the schematic-format spike's findings (`docs/history/spikes/phase02_kicad_sch_spike.md`).

---

## 1. Purpose

A second full editor, for a second full file format. This is the phase that made a from-scratch
workflow — schematic through layout — possible for the first time. `.kicad_sch` shares the same
s-expression grammar as `.kicad_pcb` (see `docs/architecture/kicad-format-and-parsing.md`) — the
lexer and lossless tree are a real, direct dividend, not a rewrite. What was genuinely new was the
*schema*: symbol library referencing, netlist semantics, and (not built) hierarchical sheet
UUID-paths.

## 2. What Was Actually Built

### 2.1 Schematic editing

| Capability | Status | Detail |
| --- | --- | --- |
| Symbol placement, with search | ✅ Done | `CREATE_SYMBOL`. |
| Move / rotate / mirror symbol | ✅ Done | `MOVE_SYMBOL` / `ROTATE_SYMBOL` / `MIRROR_SYMBOL` — mirror supports both real KiCad axes (`kicad.SetMirror`). |
| Wires | ✅ Done | `CREATE_WIRE`. |
| Junctions | ✅ Done | `CREATE_JUNCTION`. |
| Net labels | ✅ Done | `CREATE_LABEL`. |
| Power symbols (GND, VCC, etc.) | ✅ Done | Not a distinct primitive, matching real KiCad's own model — placed as a regular symbol from the hosted library, which carries real power-symbol parts (`internal/symbollib`, `TestGet_RealPowerSymbol`). |
| No-connect flags | ✅ Done | `CREATE_NO_CONNECT`. |
| Delete / edit any object | ✅ Done | `DELETE_OBJECT` / `EDIT_OBJECT`. |
| Undo / redo | ✅ Done | |
| Bus wiring, bus entries | ❌ Not built | Originally scoped (R-SCH-2 below); no `CREATE_BUS` exists. |
| Schematic-side text / graphic annotation | ❌ Not built | No equivalent of the PCB side's `CREATE_TEXT`/`CREATE_GRAPHIC`. |
| Multi-sheet hierarchy | ❌ Not built | R-SCH-8, see §6 OQ-2. |
| Symbol field editing (reference, value, footprint, datasheet, custom) | ✅ Done | |
| Automatic and manual annotation | ✅ Done | |

### 2.2 ERC and netlist

- **ERC**, via the `kicad-cli` batch-tooling boundary (`docs/architecture/manufacturing-and-batch-
  tooling.md`), with results linked back to schematic locations — real, shipped (`cmd/server/
  netlist.go`'s `handleERC`).
- **Netlist generation** is delegated to `kicad-cli`, not implemented in-house (`internal/netlist`'s
  own doc comment states this explicitly) — this makes "matches KiCad's own netlist output" true by
  construction, not by a separate diff test that could drift.

### 2.3 Schematic → PCB sync

`cmd/server/syncpcb.go` generates a PCB from a schematic, transfers nets/reference designators/
values, and adds new footprints for new symbols. **This is forward-instantiation only** — see the
Status section above. A reviewable change preview before applying sync is not confirmed built beyond
what the code path itself does; verify against the frontend before citing it as a feature.

### 2.4 Symbol library

- Platform-hosted symbol libraries via `internal/symbollib`, resolved through an **embedded
  `lib_symbols` cache only** — there is no live `sym-lib-table` lookup, and no plan document has
  since revisited that as a gap to close.
- Search across symbols by name/keyword/field — done.
- Symbol ↔ footprint association, drawing on Phase 2's footprint library — done.
- Missing-symbol state is handled visibly and non-destructively (the project still opens; nothing is
  silently substituted).
- **Per-project local symbol library (R-LIB-8) was not built.**

## 3. Decisions Taken (as they actually played out)

| ID | Decision | What actually happened |
| --- | --- | --- |
| **D-3** | Schematic → PCB sync is one-way; back-annotation deferred beyond this arc. | Held. Sync is one-way and forward-only, as decided — though narrower than originally scoped (§2.3). |
| — (retroactive) | Single-sheet-only schematic model. | **Never formally decided as a recorded product decision in any plan document.** Implementation simply proceeded on this assumption; `cmd/server/syncpcb.go`'s own doc comment cites an uncommitted planning file, not a plan doc, as the actual origin. Recorded here now so it stops being an invisible default — see OQ-2. |
| — (retroactive) | Delegate netlist generation to `kicad-cli` rather than build an in-house connectivity algorithm. | Held, and correct — real dividend of the batch-tooling boundary Phase 2 established. |
| — (retroactive) | Symbol resolution: embedded `lib_symbols` cache, not live `sym-lib-table` lookup. | Held, confirmed directly in `internal/symbollib/instantiate.go` and `internal/schsession/structural.go`. |

## 4. Non-Functional Requirements (as originally targeted — not independently re-measured for this rewrite)

| Metric | Target |
| --- | --- |
| Schematic sheet open, 200 symbols | ≤ 1.0s |
| Netlist generation, medium schematic | ≤ 2.0s |
| Update-PCB-from-schematic, medium board | ≤ 5.0s |

These were the original targets. This rewrite did not re-benchmark them — treat as unverified until a
real measurement (e.g. via `backend/cmd/corpusbench`-style tooling) exists.

## 5. Risks and Open Questions

| ID | Item | Status |
| --- | --- | --- |
| **RK-1** | The schematic editor was flagged, before building, as the most likely source of a year-long overrun in the whole arc. | **Built without the staged rollout this risk anticipated** — full capture, library, netlist/ERC, and forward-instantiation sync were built directly. This did not visibly block delivery, but S3-5 (usability) was never run, so whether the result is actually *good*, not just *built*, remains unverified. |
| OQ-2 | Is multi-sheet hierarchy required, or is single-sheet enough? | **Never formally resolved as a recorded product decision.** Implementation proceeded single-sheet-only anyway (see §3). **Owner: Product — confirm retroactively whether single-sheet-only is the intended answer, since it was decided without going through a documented process.** |
| OQ-7 | Are hosted KiCad standard libraries (footprint and symbol) redistributable under their license terms as part of a commercial SaaS? | **Still genuinely open.** The symbol library was built and shipped anyway, same sequencing call Phase 2 made explicit for footprint libraries. **Legal sign-off must land before public launch**, not before more code is written against these libraries. |
| — (new) | Bus wiring and schematic-side text/graphics were in the original scope and were not built. Was this a deliberate cut or a drop? | **Open.** Not recorded anywhere as a deliberate non-goal — flagging here so it's a decision, not an accident, if it stays unbuilt going forward. |

## 6. Explicit Non-Goals (as-built)

- ❌ Back-annotation, PCB → schematic (deferred beyond this arc, `docs/history/ROADMAP.md`).
- ❌ Live/tier-2 DRC or routing (Phase 7).
- ❌ Manufacturing export, BOM, sourcing (Phases 5/8).
- ❌ SPICE or any circuit simulation.
- ❌ Multi-EDA schematic import.
- ❌ Bus wiring, schematic text/graphics, multi-sheet hierarchy — not decided as non-goals, but not
  built; see §5.

## 7. Exit Gate — Not Yet Formally Passed

Every piece of the intended end-to-end workflow (schematic capture, netlist, sync, footprint
placement, tier-1 routing) exists and works individually, but:

1. The full end-to-end flow has never been exercised as one literal single test or verification pass.
2. S3-3 (byte-exact round-trip) is genuinely tested piecemeal but not wired into a blocking gate —
   `internal/kicad/roundtrip_test.go` still only globs `*.kicad_pcb`.
3. Sync only holds for the forward-instantiation scope actually built — no net-reassignment, no
   removed-part flagging.
4. The usability check (S3-5, n≥5) has never been run.

Closing this phase properly means: (1) one real end-to-end run of the described flow, (2) extending
`internal/kicad/roundtrip_test.go`'s glob to include a real `.kicad_sch` corpus so the round-trip
guarantee is a blocking test, not several passing unit tests that happen to cover the same property
piecemeal, (3) either running S3-5 or explicitly documenting a decision to defer it, and (4) a
product decision recorded here on multi-sheet hierarchy (OQ-2), replacing the implicit single-sheet
default currently in place.
