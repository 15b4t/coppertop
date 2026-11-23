# Phase 2 Spike Report — `.kicad_sch` Format Investigation

**Spike:** `docs/history/plan/phase_02.md` §8 item 1 ("Schematic format spike"), gating criterion **S2-4**.
**Read before this spike:** `docs/architecture/phase_03.md` (every mechanism there is a hypothesis
this report confirms, corrects, or leaves open — nothing in that document was treated as already
true). **This report supersedes phase_03.md Δ1/Δ2/Δ4's status from "hypothesis" to "checked
against real files"** for the specific claims addressed below; phase_03.md itself should be updated
to cite this report once it's read.

**Deliverables produced:**
- `backend/testdata/schematics/` — 3 real, cited `.kicad_sch` files (`SOURCES.md` there has full
  provenance).
- `backend/internal/schview/` — a new, small Go package that parses and extracts symbols, wires,
  junctions, and hierarchical sheets from a real file using `internal/kicad`'s existing
  lexer/parser/serializer **completely unmodified**, plus a minimal SVG renderer. All claims below
  are backed by passing tests in `backend/internal/schview/schview_test.go`, not by inspection.

---

## 1. Grammar reuse (Δ1): confirmed, with one real caveat

**Confirmed:** the tokenizer and the generic `Node`/list-parsing algorithm
(`internal/kicad/lexer.go`, `internal/kicad/parser.go`'s `parseList`/`parseValue`) are completely
format-agnostic. Every one of the three real files parses and — critically — **round-trips
byte-exact** through the unmodified lexer, parser, and serializer
(`TestParseSourceRoundTrip`, `backend/internal/schview/schview_test.go`). Nothing in the tokenizer
or tree structure needed to change to handle `.kicad_sch` syntax.

**The caveat:** `kicad.Parse` (the one exported entrypoint, `internal/kicad/parser.go`) hardcodes a
single check —

```go
if root.Head() != "kicad_pcb" {
    return nil, fmt.Errorf("kicad: unsupported file: first token is %q, want \"kicad_pcb\"", root.Head())
}
```

— which unconditionally rejects a real `.kicad_sch` file's own `kicad_sch` root head. This is not a
grammar problem; it is a single literal-string gate in the one function every caller outside the
package has to go through. Per this task's constraint, `internal/kicad`'s files were not modified
(they are under active parallel edit); instead, `schview.ParseSource` swaps the fixed 10-byte
`"(kicad_sch"` prefix for `"(kicad_pcb"` before calling `kicad.Parse`, then restores the original
head atom's `Raw` text on the returned tree. Every other byte flows through `kicad.Parse`/
`kicad.Serialize` untouched, and `TestParseSourceRoundTrip` diffs the final output against the real
original file bytes (not the shimmed copy) to prove the restoration is exact.

**Recommendation for Phase 3:** before any real schematic work starts, generalize `kicad.Parse` to
accept the expected head (or a small accepted set) instead of hardcoding `"kicad_pcb"` — e.g.
`Parse(ctx, src, "kicad_pcb")` / a package-level `ParseSchematic` sibling, or drop the check from
`Parse` entirely and let each caller (`internal/view` for PCB, the new schematic package for `.sch`)
validate its own expected head. This is a small, well-scoped, low-risk change — but it is a real
line item Phase 3 needs that architecture/phase_03.md Δ1 did not call out, because nothing before
this spike had actually tried to call `kicad.Parse` on a non-`.kicad_pcb` file.

---

## 2. Symbol library resolution (Δ2): embedded cache, confirmed; no sym-lib-table dependency observed

**Real answer, checked against all three files, all 82 placed symbols across them:** every symbol
instance's `lib_id` (e.g. `"complex_hierarchy_schlib:POT"`) resolves against **that same file's own
embedded `(lib_symbols ...)` cache** — a block near the top of the file containing one full symbol
definition (graphics, pins, electrical types) per distinct `lib_id` actually placed in that file.
`schview.Extract` builds the set of cache keys and cross-checks every placed symbol's `lib_id`
against it; `UnresolvedLibIDs` is empty on all three real files
(`TestExtractArduinoUno`, `TestExtractComplexHierarchy`, `TestExtractAmpliHtSharedInstancePaths`).

No file in this corpus needed a `sym-lib-table` lookup to render what was already saved — the cache
is fully self-contained per file. This answers architecture/phase_03.md Δ2's open question **for
rendering an already-saved file**: embedded cache is authoritative and sufficient, at least for that
use case. A live `sym-lib-table` lookup would still matter for *editing* (placing a brand-new symbol
that doesn't exist in the file yet, or re-linking to a newer library revision) — this spike did not
exercise that path since it only reads real, already-saved files; that remains genuinely open for
Phase 3's editing feature, not resolved here.

**A real surprise the spike found, not anticipated by Δ2's framing:** the cache is **duplicated
per file, not shared or deduplicated across a hierarchy**. `complex_hierarchy.kicad_sch` and
`ampli_ht.kicad_sch` both place `GND`, `CP`, and `+12V` symbols, and **each file carries its own
independent copy of those three definitions** in its own `lib_symbols` block — they are not
references into a shared cache, and the two copies are not even guaranteed identical if one file's
copy were edited without touching the other's (not tested here, but structurally possible). Phase
3's own future "sync a symbol definition update across every sheet that uses it" feature is real,
unplanned scope this finding surfaces — it isn't mentioned in architecture/phase_03.md at all.

---

## 3. Hierarchical sheet UUID-paths (Δ4): confirmed structure, and the actual multi-instance mechanism

Used the `complex_hierarchy.kicad_sch` / `ampli_ht.kicad_sch` pair specifically because
`complex_hierarchy.kicad_sch` places the **same child sheet file twice** — `ampli_ht_vertical` (page
2) and `ampli_ht_horizontal` (page 3) both set `Sheetfile` to `ampli_ht.kicad_sch`, with two distinct
`(sheet ...)` node UUIDs.

**Two different `instances` shapes exist, at two different scopes — a real schema wrinkle not
called out anywhere in phase_03.md:**

1. **Root-level `(sheet_instances ...)`**: a bare list of `(path "/" (page "1"))` entries, no
   `(project ...)` wrapper. Every file in this corpus has exactly one such entry, describing only
   that file's own page number within whatever parent (or none) contains it.
2. **Per-object `(instances (project "name" (path "..." ...)))`**, nested inside every individual
   `symbol` or `sheet` node: **`project`-wrapped**, supporting (structurally, though unverified in
   this corpus) more than one parent project referencing the same shared sheet file. A sheet's own
   `path` entry carries a `(page ...)`; a symbol's carries `(reference ...)` and `(unit ...)`
   instead.

**The UUID-path format, confirmed from real bytes:** a `/`-separated chain of sheet UUIDs, rooted
at the top schematic's own `(uuid ...)` node. `ampli_ht_vertical`'s own `instances` block reads
`(path "/5b9623a5-6d01-41fc-9865-e1bc779418c8" (page "2"))` — that UUID is
`complex_hierarchy.kicad_sch`'s own root `(uuid ...)`. `TestExtractComplexHierarchy` asserts this
exactly.

**The real mechanism for "the same symbol placed twice in a hierarchical design maps to two
distinct references" (Δ4's open question, answered directly):** it is **not** two separate symbol
nodes. The physical potentiometer symbol (`lib_id` `complex_hierarchy_schlib:POT`, `uuid
00000000-0000-0000-0000-00004b3a1357`) exists exactly **once** on disk, inside
`ampli_ht.kicad_sch`. Its own `(instances (project "complex_hierarchy" ...))` block carries **two**
`path` entries — one per parent sheet placement — each resolving to a different reference:

```
(path "/5b9623a5-.../00000000-...-4b3a1333" (reference "RV1") (unit 1))   ; via ampli_ht_vertical
(path "/5b9623a5-.../00000000-...-4b3a13a4" (reference "RV2") (unit 1))   ; via ampli_ht_horizontal
```

`TestExtractAmpliHtSharedInstancePaths` asserts both entries exist with the two distinct references.
This means a schematic-side "which symbol is this" identity question has **two valid answers
depending on scope**: the symbol node's own `uuid` (one per physical definition, matches
architecture/phase_01.md §5.3's UUID-is-identity rule) versus the *(path, reference)* pair (one per
logical placement in the design tree). Phase 3's `Δ4` "update-PCB-from-schematic" sync mechanism
needs to key off the **second** one — the PCB-side footprint corresponds to a placement, not a
symbol-definition node — which is a real, previously-unstated design constraint on that sync
mechanism's implementation.

**A real corpus gap, honestly flagged rather than glossed over:** none of the three files in this
spike's corpus contain a `(sheet ...)` node with its own `(pin ...)` children (sheet I/O ports), nor
any `(hierarchical_label ...)` or `(bus ...)` node (all zero, grep-verified — see
`backend/testdata/schematics/SOURCES.md`). The two `ampli_ht` sheet instances in this demo are
electrically self-contained blocks with no signal crossing the sheet boundary. **This spike could
not verify anything about hierarchical signal connectivity, bus unrolling, or sheet-pin-to-label
matching** — the exact complexity Δ3 flags as the real algorithmic risk in netlist generation. This
is a genuine unknown carried forward, not a "probably fine."

---

## 4. What this package extracts, and what it deliberately does not

`backend/internal/schview` extracts, from a real `.kicad_sch` file, with passing tests against real
data: `version`/`generator`/root `uuid`, placed symbols (`lib_id`, position, angle, mirror, unit,
`Reference`/`Value`/`Footprint` properties, `uuid`, and every `instances` path), wires (endpoints,
`uuid`), junctions (position, `uuid`), hierarchical sheets (position, size, name, file, `uuid`,
`instances`), and the embedded `lib_symbols` cache keys. `WriteSVG` renders all of the above as a
plain SVG (wires as lines, symbols as labeled circles, sheets as labeled boxes, junctions as dots) —
confirmed to produce real, non-empty, structurally correct output for a real file
(`TestWriteSVGProducesNonEmptyOutput`). This satisfies this spike's literal bar ("render one real
file faithfully — symbols, wires, at minimum").

**Deliberately not built** (spike scope, not a production feature): labels, hierarchical labels,
no_connect markers, buses, free text, pin electrical-type interpretation, symbol graphic rendering
(the SVG draws a placeholder circle, not the symbol's real pin/body shapes from its `lib_symbols`
definition), and any cross-file hierarchy walk (a caller has to parse each `Sheet.File` separately;
nothing here resolves `Sheetfile` to an actual second parse automatically). All of these are real,
would be needed for an actual Phase 3 render, not just this spike's. Grep-verified counts across
the three files (Arduino_Uno / complex_hierarchy / ampli_ht): `no_connect` 1/2/0, `label` 26/1/4
(none of the three have any `hierarchical_label` or `bus` node at all — see §3's corpus-gap note).

---

## 5. Effort estimate for Phase 3 — real opinion, not a hedge

**RK-1's fear is justified.** The grammar-reuse dividend (§1) is real but narrow: it buys back the
tokenizer and the lossless-tree/round-trip machinery, which is genuinely the hardest, most
correctness-sensitive part of Phase 1's original build. It does **not** buy back anything about the
*schema* interpretation layer, and that layer is bigger and more varied on the schematic side than
on the PCB side for three concrete, now-evidenced reasons:

1. **More node types with real internal structure to get right.** This spike's own extractor
   already needed distinct parsing logic for symbols, wires, junctions, sheets, two different
   `instances` shapes, and an embedded-cache resolution check — and that's *before* labels,
   hierarchical labels, buses, no_connect, sheet pins, or text, none of which this spike touched.
2. **A connectivity/netlist problem with no PCB-side analog at all.** Phase 2's object lifecycle
   protocol (traces, vias, zones) never had to compute *what is electrically connected to what* —
   geometry was the whole problem. Phase 3's Δ3 (netlist generation) is a genuinely new kind of
   algorithmic surface, and this spike's corpus, by chance, contains **zero** hierarchical-label or
   bus usage to even start validating that surface against. The "delegate to kicad-cli vs. implement
   in-house" decision in Δ3 is exactly as open after this spike as before it — this spike could not
   move that question forward, because S2-4's bar was "render one file," not "generate one
   netlist," and no real kicad-cli-based comparison was attempted here.
3. **A newly-surfaced sync-identity problem Δ4 didn't anticipate.** §3 above shows that "the same
   symbol" has two different valid identities (definition-node UUID vs. placement path+reference),
   and the per-file, non-deduplicated `lib_symbols` cache (§2) means a shared-symbol edit does not
   automatically propagate across sheets. Both are real design surface for Δ4's update-PCB-from-
   schematic mechanism that no document had written down before this spike.

**Concrete recommendation:** do not estimate Phase 3 as a single block sized against Phase 1 (one
placement editor, one file format). Split it, matching the architecture document's own suggestion
that this be reconsidered if the spike found the schema materially harder: treat **"schematic
capture: read, render, place symbols/wires, save with byte-exact round-trip"** as roughly
Phase-1-sized (bounded, and this spike's own extractor is direct evidence that reading and rendering
the format is *not* the hard part) — and treat **"netlist generation + hierarchical connectivity +
PCB sync (Δ3/Δ4)"** as a second, separately-estimated body of work comparable in size to Phase 2's
entire object-lifecycle-protocol effort, because it is solving a problem (electrical connectivity
inference across an arbitrary hierarchy) that nothing built in Phases 1 or 2 remotely resembles.
Estimating the two together as one number, discounted for "same grammar," is how RK-1's year-long
overrun risk actually materializes.

---

## 6. Verification performed

- `go build ./...` — whole module, unchanged and passing (`internal/kicad` untouched).
- `go test ./...` — whole module passing, including this package's own tests
  (`internal/schview`) and the pre-existing suite (`internal/kicad`'s T-1-style round-trip tests
  among them), no regressions.
- `golangci-lint run ./internal/schview/...` — 0 issues.
- All numeric claims above (`27 symbols`, `1 no_connect`, `0 hierarchical_label`, etc.) are asserted
  in `backend/internal/schview/schview_test.go` against the real files in
  `backend/testdata/schematics/`, independently cross-checked with `grep -c` against the same real
  files (both counting methods agree).

**Not verified, out of this spike's timebox:** KiCad 8/9 `.kicad_sch` schema (no such file was found
anywhere on this machine — see `backend/testdata/schematics/SOURCES.md`), any bus/hierarchical-label
connectivity, symbol graphic/pin-shape rendering fidelity, and any comparison against `kicad-cli`'s
own netlist or ERC output (Δ3's OQ-13, Δ4's OQ-12 remain exactly as open as before this spike).
