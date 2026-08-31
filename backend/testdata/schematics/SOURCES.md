# Schematic corpus sources

Sourced 2026-08-13 for the Phase 2 `.kicad_sch` format spike
(`docs/plan/phase_02.md` §8 item 1, `docs/spikes/phase02_kicad_sch_spike.md`). Same discipline as
`backend/testdata/boards/SOURCES.md`: cite exactly where each file came from and its real,
file-verified `(version …)`/`(generator …)`, never a guessed value.

All three files are real KiCad-authored files, unmodified byte-for-byte from their packaged form —
no transformation was applied (unlike `large.kicad_pcb` in the boards corpus).

## Package provenance

Both files below came pre-installed on this machine via Debian packages, not fetched from a
third-party repo:

- `kicad-demos` **7.0.11+dfsg-1build4** (`dpkg -l`), upstream source
  `https://gitlab.com/kicad/code/kicad.git`, path `demos/*`. License per
  `/usr/share/doc/kicad-demos/copyright`: `demos/*` is `Copyright: 1992-2017, KiCad Developers …
  License: GPL-2+`.
- `kicad-templates` **7.0.9-1** (`dpkg -l`), upstream source
  `https://gitlab.com/kicad/libraries/kicad-templates`. License per
  `/usr/share/doc/kicad-templates/copyright`: `Files: * … License: CC-BY-SA-4.0-with-exception`
  (KiCad's own templates carry an explicit exception waiving ShareAlike for *designs* built from the
  template, not the template file itself).

Both are KiCad **7**-era files — the same major version already on the PCB-side version allowlist
(`internal/kicad/versions.go`) and the version the `kicad-cli` sandbox (architecture Δ3) was
verified against. **No KiCad 8/9 `.kicad_sch` file was found anywhere on this machine** (checked
with `find /usr/share/kicad -iname "*.kicad_sch"` — every result is version `20221206` or
`20230121`, `generator eeschema`, no `generator_version` field). This is a real corpus gap, not a
choice: Phase 3's own corpus sourcing will need to find or export a KiCad 8/9 schematic
independently, the same way the PCB corpus had to relax its own version constraint for
`medium.kicad_pcb`.

## Arduino_Uno_v10.kicad_sch

Added 2026-08-31, same v10-compatibility check as `../boards/SOURCES.md`'s
`small_v10.kicad_pcb` (see that entry for the real-kicad-cli-10.0.6
provenance discipline and why "derived via real `sch upgrade`" was chosen
over hunting a third-party v10 schematic).

- **Derived, not independently sourced**: `Arduino_Uno.kicad_sch` (below),
  passed through real `kicad-cli 10.0.6 sch upgrade --force`. Same
  CC-BY-SA-4.0-with-exception license as the original.
- Raw header lines (verbatim from file):
  ```
  (kicad_sch
    (version 20260306)
    (generator "eeschema")
    (generator_version "10.0")
  ```
- Unlike the PCB side, this codebase found no schematic-side semantic
  format change blocking enough to need its own fix this session — the
  net-code removal that motivated `small_v10.kicad_pcb` is a `.kicad_pcb`-
  only concept (`.kicad_sch` has never carried numeric net codes; nets are
  electrical, resolved at netlist-export time via kicad-cli, not stored
  per-wire in the schematic file itself). Structural diffing against the
  v7 original found only additive fields this codebase doesn't read
  (`body_style`, `do_not_autoplace`, `duplicate_pin_numbers_are_jumpers`,
  `show_name`, `in_pos_files`) — inert, same as the PCB side's inert new
  fields.
- Added to `internal/kicad.SupportedSchematicVersions` (`sch_versions.go`)
  alongside this file. Incidentally also resolves this file's own
  previously-noted gap one section up ("no KiCad 8/9 `.kicad_sch` file was
  found") for the newer end of that range, though it's KiCad 10, not 8/9
  specifically — a real KiCad-8/9-authored `.kicad_sch` still hasn't been
  found or sourced.

## Arduino_Uno.kicad_sch

- Source: `kicad-templates` 7.0.9-1, path `Arduino_Uno/Arduino_Uno.kicad_sch`.
- Raw header line (verbatim from file): `(kicad_sch (version 20221206) (generator eeschema)`.
- Role in this spike: the **single-sheet** case. `(sheet …)` count is 0; the root-level
  `(sheet_instances …)` block has exactly one `(path "/" (page "1"))` entry.
- Measured shape (grep-verified, see `docs/spikes/phase02_kicad_sch_spike.md`): 9 placed symbols,
  37 wires, 1 junction, 7 embedded `(lib_symbols …)` cache entries. Every placed symbol's `lib_id`
  resolves against this file's own embedded cache — no unresolved references.

## complex_hierarchy.kicad_sch + ampli_ht.kicad_sch

- Source: `kicad-demos` 7.0.11+dfsg-1build4, path `demos/complex_hierarchy/complex_hierarchy.kicad_sch`
  and `demos/complex_hierarchy/ampli_ht.kicad_sch` (same directory, kept as a pair — the root file's
  two `(sheet …)` nodes both reference `ampli_ht.kicad_sch` as their `Sheetfile`, so it's not
  independently useful without its root).
- Raw header line (verbatim from both files): `(kicad_sch (version 20230121) (generator eeschema)`.
- Role in this spike: the **hierarchical, multi-sheet** case, and specifically a sheet that is
  instantiated *twice* from the same child file (`ampli_ht_vertical` at page 2, `ampli_ht_horizontal`
  at page 3) — the sharpest real test of how a symbol placed once in a shared sheet file maps to two
  distinct references in the parent design. See `docs/spikes/phase02_kicad_sch_spike.md` for what
  that structure turned out to be.
- Measured shape (grep-verified): `complex_hierarchy.kicad_sch` has 27 placed symbols, 44 wires, 2
  sheets, 11 embedded `lib_symbols` entries; `ampli_ht.kicad_sch` has 46 placed symbols, 81 wires, 12
  embedded `lib_symbols` entries. Every placed symbol's `lib_id` in both files resolves against that
  same file's own embedded cache — no unresolved references, no cross-file `lib_symbols` sharing
  observed.

## What was checked and rejected

`demos/pic_programmer/pic_programmer.kicad_sch` + `pic_sockets.kicad_sch` (also real, also
hierarchical, via the sibling `demos/flat_hierarchy/` root) were considered as an alternative
hierarchical pair, but `pic_programmer.kicad_sch` alone is 4,595 lines / `pic_sockets.kicad_sch` is
1,893 lines — far larger than needed to exercise the same schema shapes the `complex_hierarchy` pair
already covers at a fraction of the size, so they were left out of this corpus to keep the spike's
test fixtures small and readable. Nothing about their content was excluded for cause; a future phase
wanting a bigger real hierarchical corpus file should look there first.
