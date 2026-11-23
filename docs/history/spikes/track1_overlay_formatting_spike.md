# Track 1 Spike — Overlay Formatting Determinism

**Project:** AI-Native PCB Engineering Platform

**Document:** Spike report for `tmp/planning/architecture_and_ai_feature_build_checklist.md` Track 1
(`docs/architecture.md` Part IX), the gate that decides whether Track 4 (the overlay refactor) and
Track 5 (AI as branch writer, via the overlay) proceed, or whether AI work goes down the
single-writer, no-CRDT fallback path instead.

**Date:** 2026-09-02.

**Status:** Complete. Both criteria measured against the real, expanded Track 0 corpus
(`backend/testdata/boards/`), not a sample or a guess.

**Verdict: PASS — Track 4 is not blocked.** Criterion 1 (order independence) holds cleanly.
Criterion 2 (indistinguishability) holds for the mechanism this spike actually introduces
(base-derived indentation), but this pass surfaced a real, pre-existing, separately-scoped gap in
already-shipped `internal/kicad` node constructors that is orthogonal to the overlay question
itself — see §4.

---

## 1. The question this spike answers

Can an overlay (field patches, tombstones, and newly-created subtrees layered over an immutable
base tree, held by two or more independent, concurrently-editing actors) be serialized:

1. **Order-independently** — the same logical edit set produces byte-identical output regardless of
   which order the overlays, or their own entries, are applied in; and
2. **Indistinguishably from real KiCad output** — a generated line reads as though a real KiCad save
   produced it, not as machine-authored?

If either fails, Track 4's overlay refactor is not viable as specified, and per the checklist's own
framing, AI work (Track 5/6) proceeds instead on a second copy of the existing total-order session,
never touching the overlay/CRDT machinery.

## 2. What was built

`backend/internal/kicad/overlayspike` (throwaway, not imported by anything shipped):

- `Base` — wraps an immutable parsed `*kicad.Document`. Every method this package calls on it is
  read-only (`Children`, `Leading`, `Raw`, `Trailing`, `Kind`, `Head`, `kicad.NodeIdentity`); nothing
  in the package ever calls a mutating method on `Base`.
- `FieldPatch{Target, Head, ArgIndex, Value}` — overwrites one existing numeric argument of an
  existing, identified node's single-value child list (e.g. a footprint's `(at X Y)`).
- `Tombstone{Target}` — omits an existing, identified node and its subtree from the output.
- `CreatedSubtree{Parent, SequencePosition, Build}` — always appended as the *last* child of
  `Parent` (Part III §3.5: top-level order isn't semantically meaningful to KiCad, so append-to-end
  needs no arbitrary-position insertion machinery). `SequencePosition` orders subtrees that share one
  `Parent`, deterministically, regardless of what order the overlays that produced them are merged.
- `Overlay{Patches, Deletes, Creates}` — one actor's independent edit set.
- `Serialize(base Base, overlays ...Overlay) string` — merges every overlay and writes the result via
  a pure, read-only recursive walk of `Base` plus each `CreatedSubtree`'s own scratch document.

`Build` functions reuse **existing, already-shipped** `internal/kicad` constructors
(`Document.NewVia`, `Document.NewText`, `kicad.DetectIdentityStyle`, the exported
`kicad.FormatNumber`) rather than reinventing node-shape or number-formatting rules — per the
checklist's own explicit instruction not to invent a second formatting rule.

### The one real mechanism this spike adds: base-derived indentation

`internal/kicad/create.go`'s existing `AppendTopLevel` copies a new top-level node's indentation from
"the current last child" at insertion time. That's safe today only because Phase 1-3's session is a
single writer — nothing concurrent can be creating that sibling out from under it. An overlay held by
two independent actors has no such guarantee: if actor A's and actor B's created siblings are merged
in different orders, "the current last child" is a different, order-dependent node each time.

This spike's fix: `detectIndentUnit(base)` reads the indentation unit from **Base's own real last
child** — fixed and immutable regardless of overlay content — once per `Serialize` call, and applies
it as `"\n" + strings.Repeat(unit, depth)`. Never reads from another overlay-only, just-created
sibling. This is what makes indentation order-independent *and* keeps it correct for whichever real
format family `Base` belongs to (see below).

## 3. Criterion 1 — order independence: PASS

`TestCriterion1OrderIndependence` builds one fixed edit set over one real base
(`small.kicad_pcb` and `medium.kicad_pcb`, covering both real format families — see §4):

- Two `FieldPatch`es on the same real footprint's `(at X Y)` (X: a decimal, 12.7; Y: an integer with
  trailing zeros to trim, 5).
- One `Tombstone` on a second real footprint.
- Three `CreatedSubtree`s at root depth (two vias, one text node with an escaped-quote/backslash
  string, exercising the checklist's quoted-atom-escape coverage requirement) split across two
  simulated actors.
- One `CreatedSubtree` **nested one level inside an existing, identified footprint** (a new `(attr
  "through_hole")` child) — covering the checklist's "created node at each nesting depth" requirement
  beyond just top-level.

`Serialize` was called three ways: overlay-argument order reversed, and each overlay's own
`Patches`/`Creates` slices reversed. All three produced byte-identical output, on both corpus
families. `TestEmptyOverlayRoundTrips` additionally confirms the read-only walk itself introduces
zero drift: a `Serialize` with no overlay entries at all reproduces the real source bytes exactly, on
both files.

## 4. Criterion 2 — indistinguishability: PASS for this spike's mechanism, with a real caveat found

### 4.1 The corpus fact that made this non-trivial

A direct grep of all 29 boards now in `backend/testdata/boards/` (Track 0) found indentation is
**not** a universal constant, and neither is node shape:

| Format family | `(version …)` | Indentation | New-node shape (via/segment/etc.) |
|---|---|---|---|
| Pre-8.0 (no `generator_version`) | `20221018` | 2 spaces per depth | single-line: `(via (at X Y) (size S) …)` |
| KiCad 8.0 – 10.0 (`generator_version` present) | `20240108` and newer | 1 tab per depth | multi-line: one field per line |

Zero exceptions across all 29 boards for either fact. Depth-2 nesting (a zone's `(filled_polygon)`, a
footprint's `(pad)`) confirmed to be exactly 2× the depth-1 unit in both families.

### 4.2 What this spike's own mechanism gets right

`TestCriterion2IndentUnitMatchesRealFamily` confirms a `CreatedSubtree` lands with a tab on
`small.kicad_pcb` and 2 spaces on `medium.kicad_pcb` — the same code path, no per-family branching,
because it reads the unit from `Base` rather than hardcoding either convention. This is the part of
Criterion 2 Track 1 actually set out to answer, and it holds.

### 4.3 What it does not fix — a real, pre-existing gap, not introduced by this spike

`TestCriterion2LineShapeGap` confirms: `internal/kicad`'s existing `NewVia` (and its siblings
`NewSegment`, `NewGraphic`, `NewText`, `NewZone`) unconditionally build the **single-line** shape.
That's indistinguishable from real output on `medium.kicad_pcb`'s family (confirmed, test passes) —
but on `small.kicad_pcb`'s family, a generated via reads as visibly machine-authored: one line amid
every real sibling via spanning seven.

`NewSegment`'s own doc comment attributes the single-line choice to R-DAT-3 ("any mutation produces a
diff touching only the affected nodes," `docs/history/plan/phase_02.md`). That rationale doesn't actually
hold up under inspection: R-DAT-3 is satisfied equally by a single-line or a multi-line-per-field new
node, since neither touches any *other* node — a wholly new node's own internal line count doesn't
factor into "does this diff touch unrelated content." So this isn't a hard constraint standing in the
way of a fix; it's a real, separately-fixable content-generation completeness gap that happens to
affect every `CREATE_VIA`/`CREATE_TRACE`/etc. call against any modern-format board today, independent
of whether Track 4 ever happens. **Not fixed as part of this spike** — it touches multiple
already-shipped production constructors and would need its own real `kicad-cli` verification pass,
which is a separately-scoped task. Recorded here, in the checklist, and worth a product decision on
priority.

## 5. Conclusion

Track 4 is not blocked by anything this spike found. The overlay mechanism itself — merging
independent actors' patches/tombstones/creates and serializing them order-independently, with
formatting that's correct for whichever real format family the base document belongs to — works,
on real corpus data, across both format families this project's own boards span. The one real defect
surfaced (§4.3) lives in existing `Content`-generation code that Track 4 would inherit unchanged
either way; it is not evidence against building the overlay layer, and fixing it does not require or
block that work.

**Recommendation:** proceed to Track 4 planning. File the single-line/multi-line node-shape gap as
its own, separately-prioritized item (see the build checklist's Track 4 section and CLAUDE.md's
Phase 2 disclosed-gaps list).
