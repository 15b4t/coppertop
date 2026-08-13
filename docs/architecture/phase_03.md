# Phase 3 Architecture — Schematic Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 3 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_02.md`](phase_02.md), which is itself a delta against
[`docs/architecture/phase_01.md`](phase_01.md). Read both first.

**Version:** v0.1.0 (draft)

**Status:** Planned. **This document should be revisited once Phase 2's `.kicad_sch` spike
(`docs/plan/phase_02.md` §8) reports** — everything below is written from the grammar-level
knowledge that spike is expected to confirm (shared s-expression lexer/tree), not from a schema-level
understanding no spike has yet produced. Treat every mechanism here as a starting hypothesis, more
so than any other document in this set.

---

## Δ1. `.kicad_sch` Parsing

**What's confirmed reusable, structurally:** `.kicad_sch` is the same s-expression grammar as
`.kicad_pcb` — the lexer, the lossless `Node` type with `Leading`/`Trailing` capture, and the
serializer (`docs/architecture/phase_01.md` §5.2) are format-agnostic at the tokenizer/tree level
and need no changes to parse a schematic file's *syntax*. This is confirmed by the grammar being
s-expressions in both cases, independent of the spike.

**What is not yet known, and is exactly what the spike exists to find out:** the *schema* — which
node shapes exist (`symbol`, `wire`, `junction`, `label`, `hierarchical_label`, `sheet`,
`sheet_instances`, `symbol_instances`, `lib_symbols`, …), what `(uuid ...)` identity looks like on
schematic-only node types, and how a symbol instance references its library definition. None of
this is guessed here. A new package, `internal/kicad/schema` or a sibling to `internal/view`
(naming TBD, not load-bearing) will hold schematic-specific node interpretation, parallel to how
`internal/view` holds `.kicad_pcb`-specific interpretation today — `internal/kicad` itself
(the lexer/parser/serializer) should need zero changes, since it already only knows about generic
`Node` trees. If the spike finds otherwise, that itself is a significant finding worth surfacing
immediately, not something to work around quietly.

## Δ2. Symbol Library Resolution

A schematic symbol instance references a library symbol by some identifier (a `lib_id` in real
KiCad files, structurally) rather than embedding the full symbol definition inline every time.
**How that reference resolves — against a project's `sym-lib-table`, a hosted library, or an
embedded `lib_symbols` cache within the schematic file itself — is OPEN**, pending the spike and a
read of real exported files. KiCad itself supports more than one of these simultaneously (a cache
embedded in the file for portability, plus a live table lookup for editing) and which one this
platform treats as authoritative when they'd disagree is a real design decision, not a detail.

## Δ3. Netlist Generation — Delegate vs. Implement (new open question, same shape as Phase 2's OQ-3)

R-SCH-6 requires netlist output that matches `kicad-cli`'s own output for the same schematic,
verified by diff. Two paths satisfy that requirement by construction vs. by testing:

1. **Delegate**: run the schematic through `kicad-cli`'s own netlist export (using the Δ3 batch
   tooling boundary Phase 2 established, `docs/architecture/phase_02.md` Δ3, extended with a
   netlist-export operation). Match is guaranteed, at the cost of a subprocess round trip per
   netlist request.
2. **Implement**: walk the schematic AST in Go, build a net graph from wire/junction/label
   connectivity, and verify the result against `kicad-cli`'s output as a test rather than by
   construction. Faster (no subprocess), but net-connectivity semantics (bus unrolling, hierarchical
   label scoping, power-symbol implicit nets) are real algorithmic surface to get exactly right.

**OPEN — same category of decision as Phase 2's zone-fill question, and for the same reason not
resolved here**: this needs a real cost/latency comparison once a working `kicad-cli` sandbox
exists (Phase 2), not a guess made before either path has been tried.

## Δ4. Update-PCB-from-Schematic

The sync operation: generate a netlist (Δ3) from the current schematic, compare it against the
target PCB's current net assignments and footprint set, then apply a **diffed** set of PCB-side
mutations — add footprints present in the netlist but missing from the board, update net
assignments on existing pads, flag (not silently delete) footprints present on the board but no
longer in the netlist. This reuses Phase 2's object lifecycle protocol (Δ1 there) entirely: each
added footprint is a `CREATE_FOOTPRINT`, each net reassignment an `EDIT_OBJECT`, going through the
same undo-capturing mutation path as a manual edit — sync is not a special, unaudited code path
that bypasses the command log.

**UUID-path matching — OPEN.** Real KiCad tracks which PCB footprint corresponds to which
schematic symbol instance via a path that includes sheet instance UUIDs, so the same symbol placed
twice in a hierarchical design maps to two distinct footprints. The exact structure of that path,
and how it survives a symbol being moved between sheets, is a real file-format fact that needs
verification against a real multi-sheet exported file — not before Phase 3 starts (multi-sheet
support itself is OQ-2, possibly deferred), but before this sync mechanism is built for anything
beyond the single-sheet case.

## Δ5. Object Lifecycle Protocol Extension

New `CREATE_*` actions following Phase 2's established pattern (Δ1 there): `CREATE_SYMBOL`,
`CREATE_WIRE`, `CREATE_LABEL`, `CREATE_JUNCTION`, `CREATE_BUS`. `DELETE_OBJECT`/`EDIT_OBJECT` stay
type-agnostic and need no changes. The "where does a new node go in file order" open question from
Phase 2 (Δ1 there) applies identically here and should be checked against real KiCad schematic
saves, not assumed to match the PCB-side answer.

## Open Questions Introduced By This Document

Canonical tracking lives in `docs/plan/phase_03.md` §6; this table adds two not yet assigned IDs there.

| ID | Question | Blocks |
| --- | --- | --- |
| — | How does a schematic symbol instance resolve to its library definition — live table lookup, embedded cache, or both? (Δ2) | Symbol rendering, R-LIB-7 |
| — | Netlist generation: delegate to `kicad-cli` or implement in-house? (Δ3) | R-SCH-6, Δ4's sync mechanism |
| (existing) OQ-2 | Multi-sheet hierarchy required? | Δ4's UUID-path matching scope |
