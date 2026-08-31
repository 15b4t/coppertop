# Test fixture / seed file sources

## `blank_schematic.kicad_sch`

Added 2026-08-31 for a "New blank schematic" project-creation path
(mirroring `blank_board.kicad_pcb`'s own reasoning below, and its own
"mechanically derived, not hand-typed" discipline). Same real-world fact
applies here: no real KiCad installation ships an actual empty
`.kicad_sch` file to copy verbatim -- `eeschema` doesn't write one until a
user opens the (implicitly empty) sheet and saves it, and no
`/usr/share/kicad/template/*.kicad_sch` is actually empty (each is a real
demo schematic).

Derived from `backend/testdata/schematics/Arduino_Uno_v10.kicad_sch`
(chosen over the older v7 corpus files since KiCad 10 is this project's
newest verified-supported schematic format, per `sch_versions.go`'s
"20260306" entry) using this package's own `Parse`/`Serialize`, never
hand-typed S-expression content:

1. Parsed the real file.
2. Kept only the top-level nodes every real `.kicad_sch` file must carry
   regardless of content: `version`, `generator`, `generator_version`,
   `uuid`, `paper`, `title_block`, `lib_symbols`, `sheet_instances`. Every
   `text`, `junction`, `no_connect`, `wire`, `label`, and `symbol` was
   dropped.
3. `title_block`'s own content (that demo's `(date "mar. 31 mars 2015")`)
   and `lib_symbols`' own cached symbol definitions (9 real symbols) were
   emptied rather than dropped as whole nodes -- a fresh schematic still
   carries both nodes, just with no content yet (verified: `schsession`'s
   own `ensureLibSymbols` already handles an existing-but-empty
   `lib_symbols` node the same way as a freshly-inserted one, so this
   isn't a special case it needs to know about).
4. `sheet_instances`' single `(path "/" (page "1"))` entry was kept as-is
   -- this is the root sheet's own self-reference (verified real, distinct
   from a *placed symbol's* own `(instances (project ... (path "/<root
   sheet uuid>" ...)))`, which does need the real root uuid -- see
   `internal/kicad/create_sch.go`'s `schAtNode`/`NewSymbolInstanceParams`
   doc comments). The root `(uuid ...)` node itself is intentionally *not*
   baked into this static template as a fixed value -- `NewBlankSchematic`
   (`blank_sch.go`) replaces it with a freshly generated one on every call,
   since a schematic's root uuid is real per-document identity (every
   placed symbol's own `(instances ...)` path is keyed on it), unlike a
   `.kicad_pcb`, which carries no such document-level identity node at all.
5. Re-serialized via `kicad.Serialize`, verified self-stable (re-parse +
   re-serialize is byte-identical), and verified against real, locally
   installed `kicad-cli 10.0.6`: `sch upgrade --force` accepts it
   ("Successfully saved schematic file using the latest format") and
   `sch erc --format json` reports 0 violations.

Consumed by `internal/kicad/blank_sch.go`'s `NewBlankSchematic`, the
schematic-side counterpart to `NewBlankBoard` below -- the starting point
for a project's schematic created without an uploaded file. Same
not-a-redistributed-KiCad-asset reasoning as `blank_board.kicad_pcb`
applies: this is generated seed content derived from, not redistributing,
a third-party file (itself already derived from a KiCad template package,
see `backend/testdata/schematics/SOURCES.md`).

## `blank_board.kicad_pcb`

Unlike `internal/kicadpro/testdata/blank_project.kicad_pro` (a real KiCad-authored
file copied verbatim -- KiCad's own "New Project" wizard writes a `.kicad_pro`
immediately), **no equivalent "blank `.kicad_pcb`" file exists anywhere on a real
KiCad installation.** `pcbnew` does not write a `.kicad_pcb` at all until a user
first opens the (implicitly empty) board and saves it -- there is nothing to copy
verbatim. Checked directly: no `/usr/share/kicad/template/*.kicad_pcb` is actually
empty (each is a real demo board's fully populated file, e.g. `Arduino_Uno.kicad_pcb`,
`RaspberryPi-HAT.kicad_pcb`), and no bare "New Project" `.kicad_pcb` template ships
in the `kicad` or `kicad-templates` Debian packages.

So this file is **mechanically derived, not copied verbatim** -- following the same
method this project already used to build `backend/testdata/boards/large.kicad_pcb`
(strip a real file down using this package's own `Parse`/`Serialize`, never hand-type
S-expression content):

1. Parsed a real KiCad 9.0 board (`backend/testdata/boards/small.kicad_pcb`,
   `(version 20241229)`, confirmed on the allowlist in `versions.go`).
2. Kept only the top-level nodes every real `.kicad_pcb` file must carry regardless
   of content: `version`, `generator`, `generator_version`, `general`, `paper`,
   `layers`, `setup`, `embedded_fonts`, and the one implicit "no net" declaration,
   `(net 0 "")`. Every `footprint`, `gr_line`, `gr_text`, `gr_arc`, `gr_poly`,
   `segment`, `via`, `zone`, and every named `net` was dropped.
3. Two fields inside the real board's own `setup` block are specific to *that*
   board's own editing history, not something a fresh board would carry, and were
   reset rather than copied through: `grid_origin` (was that board's own
   user-set grid reference point) reset to `(grid_origin 0 0)`, and
   `pcbplotparams.outputdirectory` (was that board's own last-used Gerber output
   path) reset to `""`. Every other `setup`/`pcbplotparams` field is a plain KiCad
   software default independent of board content, kept as-is.
4. Re-serialized via `kicad.Serialize` (this package's own formatter, driven purely
   by the real file's own captured whitespace -- no hand-formatting), then verified
   the result re-parses and re-serializes byte-identical (the same T-1 discipline
   applied to every other corpus file in this project).

This makes the resulting 2-copper-layer, full-standard-layer-stack skeleton a real,
verified structure -- not a guess at what a minimal `.kicad_pcb` looks like -- built
entirely from bytes that are all independently attested in a real KiCad file, just
with the per-board content removed rather than invented.

Consumed by `internal/kicad/blank.go`'s `NewBlankBoard`, the starting point for a
project created without an uploaded file (`cmd/server`'s "blank project" endpoint).
Not shipped to end users as a redistributed KiCad asset in the OQ-7 sense (that
question is about hosted footprint/symbol libraries served as a product feature);
this is this platform's own generated seed content, derived from -- not
redistributing -- a third-party file.
