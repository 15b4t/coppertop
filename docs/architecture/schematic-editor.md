# Schematic Editor

Topical deep-dive. Read `docs/architecture.md` first for the whole-system picture; this is "for
depth on the schematic side," not a second copy of it. Backs `docs/plan/phase_03.md` (Schematic
Editor, Done as of 2026-09-09's restructure — see that doc for success criteria and exit-gate status).

## What it is

A second, independent WebSocket session type living alongside the PCB session (`internal/session`),
not a mode of it: `backend/internal/schsession`. Same shape and conventions as the PCB side
(server-assigned UUID identity, an undo/redo stack pair, a fixed
validate → capture-inverse → patch → `doc_version++` → log → ACK mutation order) applied to
`.kicad_sch` instead of `.kicad_pcb`. It is dispatched by the same generic `Registry[T]` cache
mechanism as the PCB session (`docs/architecture/storage-and-revisions.md` covers that cache), just
instantiated as `Registry[*ws.SchematicRouter]` against different columns and blobs — a project's
board and schematic sessions are two independent in-memory documents.

## The real action set

Verified directly against `backend/internal/schsession/command.go` — this is the actual, current set,
not a paraphrase:

| Action | Kind |
| --- | --- |
| `CREATE_SYMBOL` | structural |
| `CREATE_WIRE` | structural |
| `CREATE_JUNCTION` | structural |
| `CREATE_LABEL` | structural |
| `CREATE_NO_CONNECT` | structural |
| `DELETE_OBJECT` | structural |
| `EDIT_OBJECT` | atom edit |
| `MOVE_SYMBOL` | atom edit |
| `ROTATE_SYMBOL` | atom edit |
| `MIRROR_SYMBOL` | atom edit |
| `UNDO` / `REDO` | stack replay |

That's the whole set. Two things a reader might expect that are **not** in it: there is no
`CREATE_TEXT` and no `CREATE_GRAPHIC` on the schematic side (the PCB side has both) — schematic-side
free-standing text/annotation and graphics primitives simply don't exist yet. There is also no
`CREATE_BUS` — bus wires are unsupported, full stop.

`MirrorCommand` (`structural.go`'s sibling file, the atom-edit half of `command.go`) supports both of
real KiCad's independent mirror axes (`x`, `y`, or `""` to clear) — the frontend's own mirror-toggle
UI sends `Axis: ""` on a second press of the same button to replicate eeschema's toggle-off behavior;
the backend command itself just sets whatever axis it's given, unconditionally.

## Power symbols are not a distinct primitive

There is no `CREATE_POWER_SYMBOL` action, and none is needed: a power symbol (GND, VCC, etc.) is
placed with the ordinary `CREATE_SYMBOL` action against a power-flavored entry in the hosted symbol
library, exactly matching real KiCad's own model (a power symbol is just a symbol with a power flag
set). Verified directly: `backend/internal/symbollib/library_test.go`'s `TestGet_RealPowerSymbol`
loads `power:GND` from the real library and asserts `IsPower == true` and
`ReferencePrefix == "#PWR"`. Nothing here is guessed.

## Symbol library resolution

`backend/internal/symbollib` hosts a pinned, embedded symbol seed (`New()` loads "the platform's
embedded, pinned symbol seed data" — its own doc comment). `CreateSymbol` (`structural.go`) resolves
a placed instance's definition **once per document**: on first placement of a given `SymbolID`, its
real graphics/pin definition is instantiated into the document's own `(lib_symbols ...)` cache
(`ensureLibSymbols` / `lib.Instantiate`); every later placement of the same `SymbolID` reuses that one
cached definition — this was verified against the real corpus, which never repeats a `lib_symbols`
entry for a lib_id placed multiple times, matching real KiCad's own dedup-by-lib_id convention.

**There is no live `sym-lib-table` lookup at all** — resolution is embedded-cache-only. This was a
deliberate simplification (OQ-12, resolved in the old phase plan doc this replaces), not an oversight,
and no current plan document proposes changing it.

## Netlist and ERC: delegated, not reimplemented

`backend/internal/netlist` parses a `.kicad_sch` document (`ParseSource`) and extracts components,
nets, and per-pin connectivity (`Extract`) — but netlist *generation* for the purposes that matter
(the update-PCB-from-schematic sync below, and manufacturing's BOM export) and ERC itself are both
delegated to real `kicad-cli`, not computed in-house. This was a deliberate build-vs-buy decision,
same category as the PCB side's own DRC delegation — no in-house connectivity-checking algorithm
exists for the schematic side.

## Schematic → PCB sync: forward-instantiation only

`backend/cmd/server/syncpcb.go` is where the schematic and PCB sides meet. **This is the single
biggest real gap in the whole editor, and it should not be undersold**: the sync is
**forward-instantiation only**.

- Adding a symbol in the schematic → generates a new footprint on the PCB. This part works.
- Deleting a symbol in the schematic → does **not** remove or flag the corresponding PCB footprint.
- Reassigning a net on a symbol whose footprint is already placed → does **not** propagate to the
  already-placed pads.

The file's own doc comment states this is deliberate ("this first cut implements forward
instantiation only"), with the fuller sync semantics tracked in an uncommitted backlog
(`tmp/phase-3/TODO.md`), not in any doc under `docs/`. A user who deletes a part in the schematic and
re-syncs will find the PCB silently still carrying it. Anyone building on top of this sync path (most
notably a Phase 6 AI agent proposing schematic edits) needs to know this before assuming a "sync"
button means what it sounds like it means.

## Real, disclosed gaps

- **No multi-sheet hierarchy** (R-SCH-8). Worse than simply unbuilt: whether it's even required
  (OQ-2 in the plan this replaces) was **never formally decided as a recorded product decision** —
  implementation just proceeded single-sheet-only, a choice made in an uncommitted planning file
  (`tmp/phase-3/ROADMAP.md`), not through this project's own documented decision process. If a
  hierarchy is ever needed, this is a retroactive product call waiting to be made, not just an
  engineering task.
- **No per-project local symbol library** (R-LIB-8) — hosted-and-pinned only, by design (this is more
  restrictive than the mitigation that originally scoped it called for, and was never revisited).
- **Byte-exact round-trip on `.kicad_sch` is tested piecemeal, not wired into a blocking gate** the
  way T-1 gates the PCB side. The underlying property is believed true (parse/serialize share the
  same lossless-AST machinery as the PCB side) but it isn't independently proven at the same
  confidence level.
- **The library-redistribution legal question (OQ-7) is still open** — hosted KiCad standard symbol
  and footprint libraries were shipped ahead of a legal sign-off on redistribution terms under a
  commercial SaaS, the same sequencing call the PCB side's footprint library made explicitly (D-6);
  it needs resolving before public launch, not before more code is written against it.
- **S3-5 — the phase's own 5-user timed usability check — has never been run.** Everything above
  describes what's built and wired; none of it has been checked against a real user doing real work
  in a timed session. Treat "built" and "validated" as separate claims here.
