# KiCad Format & Parsing

**Package:** `backend/internal/kicad` — the highest-risk package in the codebase, per `CLAUDE.md`'s
own layout comment. Everything in this doc is about one promise: **"your file is yours."** If this
package is wrong, the product's entire trust claim (`docs/ROADMAP.md`'s Positioning) is wrong with it.

## What it does

A hand-written recursive-descent parser and serializer for the KiCad S-expression format
(`.kicad_pcb` and `.kicad_sch`), plus a set of node constructors used by the object-creation
protocol (`session-and-protocol.md`). It builds a lossless syntax tree — not a simplified object
model — so that anything the editor doesn't touch survives a save byte-for-byte.

## The core guarantee: byte-exact round-trip

`parse → serialize` must reproduce the original file exactly, on the whole real-board corpus. This
is test **T-1**, a blocking gate (`make verify`, `go test ./...`), and it's the mechanism behind the
"your file is yours" claim — not a nice-to-have correctness check, the actual thing being sold.

Two disciplines make this possible:

- **Atoms are raw source strings.** A node's numeric-looking fields are kept as their original text
  and only parsed to `float64` for nodes the session actually mutates. Un-mutated numbers are never
  normalized, reformatted, or round-tripped through a float — doing so produces a whole-file diff on
  every save, since floating-point round-tripping doesn't reliably reproduce arbitrary source
  formatting (trailing zeros, precision, etc.).
- **`(version …)` / `(generator …)` are preserved verbatim.** The backend never rewrites these to
  claim a file was produced by real KiCad. An unrecognized version loads **read-only** with a
  warning rather than refusing the file outright or guessing how to write it — read-only viewing of
  an unsupported version is still valuable and never risks corrupting it.

## Adversarial-input hardening

Untrusted uploads are parsed with: max nesting depth 128, max source size (currently 128MB — raised
from an original 64MB cap, verified byte-exact on two real boards the smaller cap rejected, see
`backend/internal/kicad`'s size-limit history), a token cap, and a 10-second parse timeout via
`context` cancellation. Malformed or hostile input must never panic or OOM (test T-9). The first
token must be `kicad_pcb` (or the schematic equivalent); file extension and HTTP content-type are
advisory only, never trusted for format detection.

## Version support: a real, cited allowlist, not a guess

`backend/internal/kicad/versions.go`'s `SupportedVersions` map is the authoritative list of
`(version …)` integers this backend accepts for **write** access, and every entry carries an inline
citation of the real file(s) that confirmed it — this package's own documentation practice already
follows the "do not guess file-format facts" rule `CLAUDE.md` states as policy. As of this writing:

| Version integer | KiCad release | Evidence |
| --- | --- | --- |
| `20221018` | KiCad 7 (no `generator_version` field) | `testdata/boards/medium.kicad_pcb` |
| `20240108` | KiCad 8.0 | 5 independent corpus boards, all pass T-1 unmodified |
| `20241007` | KiCad 8.99 (pre-9.0 RC) | 1 corpus board, disclosed as single-file evidence |
| `20241229` | KiCad 9.0 | `testdata/boards/small.kicad_pcb` + dozens of cross-checked repos |
| `20260206` | KiCad 10.0 | Real local `kicad-cli 10.0.6` `pcb upgrade`, plus one independent third-party board |

`IsSupportedVersion`/`IsSupportedSchematicVersion` gate write access directly off this map — nothing
else determines whether a project can be edited versus loaded read-only.

## Two real format families, and why that matters for anything the backend *creates*

A direct grep of the full corpus (29 boards as of the 2026-09-02 Track 1 spike, see
`docs/spikes/track1_overlay_formatting_spike.md`) found KiCad's own output is **not** one consistent
shape:

| Format family | `(version …)` | Indentation | Newly-written node shape |
| --- | --- | --- | --- |
| Pre-8.0 | `20221018` | 2 spaces per depth | single-line: `(via (at X Y) (size S) …)` |
| 8.0 – 10.0 (`generator_version` present) | `20240108` and newer | 1 tab per depth | multi-line: one field per line |

Zero exceptions across all 29 boards for either fact. This matters because every node the backend
itself constructs (`CREATE_VIA`, `CREATE_TRACE`, `CREATE_GRAPHIC`, `CREATE_TEXT`, `CREATE_ZONE` — see
`session-and-protocol.md`) has to pick a shape, and picking the wrong one for a board's real family
makes generated content visibly machine-authored next to real siblings.

**This was a real, disclosed gap — since fixed.** As of 2026-09-02, `NewVia`/`NewSegment`/
`NewGraphic`/`NewText`/`NewZone` (`backend/internal/kicad/create.go`) unconditionally emitted the
single-line shape regardless of the target board's format family — correct on pre-8.0 boards,
visibly wrong on the majority-format 8.0+ boards. Two follow-up commits closed this:
`538ea07` ("Make NewVia/NewSegment version-aware") and `0ee0e99` ("Make NewGraphic/NewText/NewZone
version-aware," ISS-15). **Do not cite this as an open gap** — it was true as of the spike and as of
`CLAUDE.md`'s 2026-09-02 status paragraph, and is exactly the kind of thing this doc-restructure
exists to catch going stale. Verify against `backend/internal/kicad/create.go`'s current logic
(it should branch on the base document's detected format family, not just always emit one shape)
before repeating either claim.

## The overlay-formatting spike, and what it means for AI work

The 2026-09-02 spike (`docs/spikes/track1_overlay_formatting_spike.md`) is the load-bearing
prerequisite for `docs/architecture.md`'s proposed AI/overlay design (Phase 6, `plan/phase_06.md`).
It asked: can a base tree plus independently-held overlays (field patches, tombstones, new subtrees
from separate actors) serialize order-independently and indistinguishably from real KiCad output?

**Result: pass, with one caveat already covered above.** Order-independence held cleanly across
both format families. Indistinguishability held for the one new mechanism the spike introduced
(`detectIndentUnit(base)` — reads the real indentation unit from the base document's own last child,
never from another overlay-only sibling, so it stays correct and order-independent regardless of
merge order). The node-shape gap it surfaced was pre-existing in already-shipped code, not caused by
the overlay mechanism, and is now fixed per above. **Conclusion for Phase 6: the overlay refactor is
not blocked by anything this spike found** — but the spike is one prerequisite step among several
(see `plan/phase_06.md`); it does not mean the overlay refactor itself has started.

## The honest risk underneath all of it

**The real-file round-trip corpus (T-1) is 34 real `.kicad_pcb` files**, not three — `small`/`medium`/
`large`/`small_v10` plus 30 more added in a 2026-09-01 "Track 0" sourcing pass (commit `dcb101d`),
which also added 29 real `.kicad_sch` files and EasyEDA/Altium import fixtures (76 real files total,
verified by directly listing `backend/testdata/` on 2026-09-09 — this section previously undercounted
it as "three boards... ~29 boards for narrower checks," itself a smaller instance of the same
documentation drift `docs/ROADMAP.md`'s RK-8 tracks). `docs/ROADMAP.md`'s RK-8 names growing this
further as the cheapest, highest-leverage risk still open in the whole system: every "verified against
real data" claim in this document, and in every phase document that cites T-1, is only as strong as
whatever corpus actually backed the check being cited, and 76 files is real progress but still not
"a few hundred." This is Phase 6's own first prerequisite step (corpus expansion, R-AI-1) — in
progress as of 2026-09-09, not unstarted.
