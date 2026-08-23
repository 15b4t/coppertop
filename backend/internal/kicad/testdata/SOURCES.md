# Test fixture / seed file sources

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
