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

## Track 0 corpus expansion (2026-09-01)

25 additional real, license-verified `.kicad_sch` files added below, same discipline as
`../boards/SOURCES.md`'s own Track 0 section (which this section is the schematic-side twin
of — read that section's intro for the full method: `gh api search/code` to find candidates,
`gh api repos/<owner>/<repo> --jq '.license.spdx_id'` for the first license pass, the repo's own
`LICENSE`/`LICENSE.md` text when the API returns null/NOASSERTION, `head -c 30` to confirm the
literal `(kicad_sch` token before counting a download).

**Verified against this codebase's own real parser**: every file below was parsed with
`ParseAs(..., RootKiCadSch)` and re-serialized; all 25 round-trip byte-exact (checked with a
throwaway test during this pass, since no permanent T-1-equivalent test iterates
`testdata/schematics` yet — that's part of the same future formatting-determinism spike this
corpus is a prerequisite for). **Seven files are real KiCad 8.0 (`(version 20231120)`,
`generator_version "8.0"`)** — `OpenMD.kicad_sch`, `OpenMD_Drivers.kicad_sch`,
`OpenMD_VSupply.kicad_sch`, `openmower.kicad_sch`, `roba_pmw3610.kicad_sch`,
`xrp_controller.kicad_sch`, `xrp_core.kicad_sch` — and **one is real KiCad 6.0**
(`m5stack_extport.kicad_sch`, `(version 20211123)`, no `generator_version` field at all, which
matches this corpus's own PCB-side precedent that the field didn't exist yet at that point).
**None of these eight version integers are on `internal/kicad/sch_versions.go`'s
`SupportedSchematicVersions` allowlist**, so `TestSchematicCorpusVersionsAreAllowlisted` now
fails for those eight until that allowlist is deliberately extended — real-file-verified, with
a `sch_versions.go` comment following the existing `"20250114"`/`"20260306"` entries' own
discipline (kicad-cli `sch upgrade`/`erc` corroboration where possible). **That extension is
explicitly not done in this pass** — it's out of this task's scope (corpus sourcing only,
touching only these two testdata directories and their `SOURCES.md` files), and it's exactly
the "closing several disclosed test gaps" follow-up work this corpus expansion exists to feed,
not something to improvise here. **`go test ./...` will not be fully green until that follow-up
lands** — flagging this loudly rather than letting it surface as a surprise.

**Gap-closing constructs found** (`docs/architecture.md` Part I §1.4 / `docs/plan/phase_03.md` —
this corpus previously had zero real hierarchy/bus examples and no KiCad 8.x file at all):

- **A real KiCad 8.x-era schematic**: closes this gap outright, and abundantly — 7 of the 25
  files below are genuine KiCad 8.0 (`generator_version "8.0"`, see the version list above).
  `OpenMD.kicad_sch` is the clearest single example (root sheet of a real motor-driver-board
  project, paired with its own real KiCad-8.0 PCB in `../boards/SOURCES.md`).
- **`hierarchical_label`**: `OpenMD.kicad_sch` (25 instances) and its child `OpenMD_Drivers.kicad_sch`
  (13) and `OpenMD_VSupply.kicad_sch` (4); `bitaxeGamma_esp32.kicad_sch` (10); `gb_cartridge.kicad_sch`
  (9); `virgo_hdmi.kicad_sch` (1).
- **`global_label`**: `xrp_core.kicad_sch` (81 — a SparkFun child sheet), `voron_display.kicad_sch`
  (69), `teensy_eth.kicad_sch` (18), `roba_pmw3610.kicad_sch` (13), `pmw3610.kicad_sch` (15),
  `vorontap_photosensor.kicad_sch` (11), `gb_ags_cpu.kicad_sch` (2), `bitaxeGamma.kicad_sch` (1),
  `bitaxeGamma_esp32.kicad_sch` (1).
- **`bus`**: `gb_ags_cpu.kicad_sch` (86 — a real reverse-engineered original Game Boy CPU-board
  schematic), `cynthion_root.kicad_sch` (32), `gb_cartridge.kicad_sch` (24), `virgo_hdmi.kicad_sch`
  (12) — real System76 laptop mainboard HDMI sub-sheet.
- **`(sheet ...)` / `sheet_instances` multi-sheet hierarchy**: present in 13 of the 25 root files
  below (`bitaxeGamma.kicad_sch` 4 sheets, `OpenMD.kicad_sch` 5, `openmower.kicad_sch` 6,
  `xrp_controller.kicad_sch` 4, `artix_dc_scm.kicad_sch` 10, `nestmini.kicad_sch` 6,
  `OpenMD_Drivers.kicad_sch` 3 — a *child* sheet that is itself a further hierarchy root,
  `a0.kicad_sch` 3, `recamera_poe.kicad_sch` 2, plus the four System76/Game-Boy/etc. root+child
  pairs described individually below) — real multi-sheet projects, not the synthetic single-file
  case this corpus previously only had via `complex_hierarchy.kicad_sch`/`ampli_ht.kicad_sch`.

Several of the files below are root-sheet-plus-child-sheet pairs from the same real project (same
spirit as the existing `complex_hierarchy.kicad_sch` + `ampli_ht.kicad_sch` pair above); they're
grouped into one entry each rather than one entry per file to avoid repeating the same repo/license
citation.

### bitaxeGamma.kicad_sch + bitaxeGamma_esp32.kicad_sch

- Source repo: https://github.com/bitaxeorg/bitaxeGamma, files `bitaxeGamma.kicad_sch` (root) and
  `esp32.kicad_sch` (one of its child sheets), commit `f04c421e28d2` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field + repo's own `LICENSE` file text (see
  `../boards/SOURCES.md`'s `bitaxeGamma.kicad_pcb` entry for the same project's PCB).
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root has
  4 `(sheet ...)` nodes, 15 direct symbols, 1 `global_label`. Child `esp32.kicad_sch` has 26
  symbols, 10 `hierarchical_label`, 1 `global_label`.
- SHA-256: `bitaxeGamma.kicad_sch` =
  `ee54f12bcb81910f22641d3371ce7fa6820f9bc49c836f21fc80227985d6a168`;
  `bitaxeGamma_esp32.kicad_sch` =
  `c5e300dd14ed59da91c92199aa2313e3d85e7eb429c459f7c9990389939e770f`. Fetched 2026-09-01.

### OpenMD.kicad_sch + OpenMD_Drivers.kicad_sch + OpenMD_VSupply.kicad_sch

- Source repo: https://github.com/CrabLabsLLC/OpenMD, files `OpenMD.kicad_sch` (root),
  `Drivers.kicad_sch` and `VSupply.kicad_sch` (two of its five child sheets), commit
  `eb1391f8835d` (branch `develop`, the repo's default).
- License: CERN-OHL-W-2.0 — GitHub License field + repo's own `LICENSE` file text (see
  `../boards/SOURCES.md`'s `OpenMD.kicad_pcb` entry).
- `(version 20231120)`, `generator_version "8.0"` — **real KiCad 8.0, not yet allowlisted** (see
  this section's intro). Root has 5 sheets, 22 direct symbols, **25 `hierarchical_label`**.
  `OpenMD_Drivers.kicad_sch` is itself a further hierarchy root (3 more sheets) with 13
  `hierarchical_label`. `OpenMD_VSupply.kicad_sch` has 16 symbols, 4 `hierarchical_label`. The
  strongest KiCad-8.x + hierarchy + hierarchical_label combination found in this pass.
- SHA-256: `OpenMD.kicad_sch` = `72361bae641b7c72f62c07667db4c6545b3856ac45b6375109fd49c356acdbe3`;
  `OpenMD_Drivers.kicad_sch` = `2159babc6bbf84345f7bf10cc28a0371b27af25512affd59f7efaed4d49bfd74`;
  `OpenMD_VSupply.kicad_sch` = `8acc068a7aa9b7636db8bb398b8418c28c148d97532b4a4bf8e8ea748706d180`.
  Fetched 2026-09-01.

### openmower.kicad_sch

- Source repo: https://github.com/xtech/hw-openmower-universal, file
  `hw-openmower-universal.kicad_sch`, commit `62dd369044c0` (branch `main`).
- License: CC-BY-4.0 — GitHub License field + repo's own `LICENSE` file text (see
  `../boards/SOURCES.md`'s `openmower.kicad_pcb` entry).
- `(version 20231120)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). 6 `(sheet ...)` nodes, 10 direct symbols.
- SHA-256: `a0293e97069a6e010e5027037905acf6da2ced8c66dc8dd4663e4be1243bd6c3`. Fetched 2026-09-01.

### xrp_controller.kicad_sch + xrp_core.kicad_sch

- Source repo: https://github.com/sparkfun/SparkFun_XRP_Controller, files
  `Hardware/SparkFun_XRP_Controller.kicad_sch` (root) and `Hardware/core.kicad_sch` (one of its
  four child sheets), commit `86c4cd7fbc40` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text (see `../boards/SOURCES.md`'s
  `xrp_controller.kicad_pcb` entry).
- `(version 20231120)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). Root has 4 sheets, 10 direct symbols, 0 direct labels. Child `xrp_core.kicad_sch` has
  57 symbols and **81 `global_label`** — the largest global_label count in this pass.
- SHA-256: `xrp_controller.kicad_sch` =
  `d447d065bb8a82b8cb68d673c0d67a83e9bf32a8be658f27a8cdf9856dfdbad7`; `xrp_core.kicad_sch` =
  `d9732cacbe5cbce3b09b3b93ac613cf46ba91999c398009c37935f0c5db238b3`. Fetched 2026-09-01.

### virgo_root.kicad_sch + virgo_hdmi.kicad_sch

- Source repo: https://github.com/system76/virgo (real System76 laptop mainboard), files
  `pcb-rpl-uph/virgo-rpl-uph.kicad_sch` (root) and `pcb-rpl-uph/hdmi.kicad_sch` (one of its many
  child sheets), commit `a7d78d52d0bc` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field (see `../boards/SOURCES.md`'s `virgo.kicad_pcb`
  entry for the same project's PCB).
- `(version 20230121)`, no `generator_version` (real KiCad 7). Root is a large single dump (34
  direct symbols, 16 `bus` references, 517 KB) referencing many further child sheets beyond just
  `hdmi.kicad_sch`. `virgo_hdmi.kicad_sch` itself has 7 symbols, 1 `hierarchical_label`, 12
  `bus` references — a real laptop HDMI sub-circuit using bus notation for the TMDS/DDC group.
- SHA-256: `virgo_root.kicad_sch` =
  `754ac116be14479c187564794a5f66a152ed40acfa127f7d6d16940368070fb4`; `virgo_hdmi.kicad_sch` =
  `5152840ca79800decab6a7620a666acc4846f8f4bd5544bc781869bec1280b33`. Fetched 2026-09-01.

### gb_ags_cpu.kicad_sch + gb_cartridge.kicad_sch

- Source repo: https://github.com/Gekkio/gb-schematics (real reverse-engineered original Game
  Boy schematics, `AGS-CPU-11` revision), files `AGS-CPU-11/AGS-CPU-11.kicad_sch` (root) and
  `AGS-CPU-11/cartridge.kicad_sch` (one of its child sheets), commit `032eb9c25781` (branch
  `main`).
- License: CC-BY-4.0 — GitHub License field.
- `(version 20230121)`, no `generator_version` (real KiCad 7). Root has 55 direct symbols, 2
  `global_label`, **86 `bus` references** — the largest bus count in this pass, a genuinely
  bus-heavy retro-console schematic. `gb_cartridge.kicad_sch` has 27 symbols, 9
  `hierarchical_label`, 2 `global_label`, 24 `bus` references.
- SHA-256: `gb_ags_cpu.kicad_sch` = `ae46321ba65eed9f74ec55793e32159a9cb7f648bb56fafc6fd3f4881492a63b`;
  `gb_cartridge.kicad_sch` = `19380974445178a9688ea1d102ec8a8c233854b8bf63a715a026125a24214cc6`.
  Fetched 2026-09-01.

### cynthion_root.kicad_sch

- Source repo: https://github.com/greatscottgadgets/cynthion-hardware, file `cynthion.kicad_sch`,
  commit `13aa71c2fb0b` (branch `main`).
- License: CERN-OHL-P-2.0 — GitHub License field (see `../boards/SOURCES.md`'s
  `cynthion.kicad_pcb` entry for the same project's PCB, which independently closes the
  copper-arc gap).
- `(version 20230121)`, no `generator_version` (real KiCad 7). Root sheet is minimal (2 direct
  symbols) but references many child sheets (`ram.kicad_sch`, `bank0_1.kicad_sch`, etc., not
  individually fetched); **32 `bus` references** at the root level.
- SHA-256: `eca9bda94e301f054081c860a184768a242c477a9da9aadd6825ba443cdd1d51`. Fetched 2026-09-01.

### m5stack_extport.kicad_sch

- Source repo: https://github.com/m5stack/M5_Hardware, file
  `KiCad/Projects/Module_ExtPort_For_Core2/Module_ExtPort_For_Core2.kicad_sch`, commit
  `a240115c94b1` (branch `master`).
- License: MIT — GitHub License field.
- `(version 20211123)`, **no `generator_version` field at all** — this is genuinely **KiCad 6.0**
  (the field was introduced after this; the file's own `(lib_symbols ...)` cache and `(symbol
  ...)` placement structure are already the modern post-KiCad-6 S-expression schematic format,
  not the pre-6 plain-text EESchema format, so it's structurally compatible with this codebase's
  parser — confirmed by a real parse→serialize round-trip, not assumed). Single-sheet, 20
  symbols, 1 `lib_symbols` cache. The oldest schematic-format file in this corpus by version
  integer; **not yet on the schematic allowlist** (see intro) alongside the KiCad-8.0 files.
- SHA-256: `a54c07def283dc09ca7b73960eb743e5073f212258896f86410ef7cbff88dfd5`. Fetched 2026-09-01.

### artix_dc_scm.kicad_sch

- Source repo: https://github.com/antmicro/artix-dc-scm (real Antmicro FPGA System-on-Module
  carrier board), file `artix-dc-scm.kicad_sch`, commit `b9856f78179f` (branch `main`).
- License: Apache-2.0 — GitHub License field.
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root
  has **10 `(sheet ...)` nodes** — the most sheets of any single root file in this pass — 0
  direct symbols. The PCB counterpart from the same repo was found and downloaded but rejected
  for size (45+ MB and still growing; see `../boards/SOURCES.md`'s "Rejected in this pass"
  table) — only the schematic was kept.
- SHA-256: `ee52774eec7e2664d0b227227f8cba73f3c3888f747187b4ec46774ebd741d07`. Fetched 2026-09-01.

### nestmini.kicad_sch

- Source repo: https://github.com/iMike78/nest-mini-drop-in-pcb, file
  `nest-mini-v2-drop-in-pcb.kicad_sch`, commit `309699fab697` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field (see `../boards/SOURCES.md`'s
  `nestmini.kicad_pcb` entry for the same project's PCB).
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root
  has 6 `(sheet ...)` nodes, 0 direct symbols (a pure "table of contents" root sheet — all
  components live in its child sheets, e.g. `esp32.kicad_sch`, `audio.kicad_sch`, not
  individually fetched).
- SHA-256: `b36e9fdfd15c8ef3ddecadded177463167be84cfeea16d441e7857ebd3bd169b`. Fetched 2026-09-01.

### voron_display.kicad_sch

- Source repo: https://github.com/VoronDesign/Voron-Hardware (real Voron 3D-printer project),
  file `V0_Display_RP2040/KiCad/V0_Display_RP2040.kicad_sch`, commit `5e5fca576138` (branch
  `master`).
- License: GPL-3.0 — GitHub License field.
- `(version 20230121)`, no `generator_version` (real KiCad 7, already allowlisted). Single-sheet,
  69 direct symbols, **69 `global_label`**.
- SHA-256: `22d711cfbcaa83e7d869458325c4964ecd46b29bdb80997e6e785c250056c24a`. Fetched 2026-09-01.

### vorontap_photosensor.kicad_sch

- Source repo: https://github.com/VoronDesign/Voron-Tap (real Voron 3D-printer nozzle-probe
  project), file `OptoTap/Tap_Photosensor_PCB_v2/Tap_Photosensor_PCB.kicad_sch`, commit
  `29e900094a0f` (branch `main`).
- License: GPL-3.0 — GitHub License field.
- `(version 20230121)`, no `generator_version` (real KiCad 7, already allowlisted). Single-sheet,
  35 direct symbols, 11 `global_label`.
- SHA-256: `d75dfe11be062d975b29f3790098d68ebc71ce38163d4c099c9e84d201cbe04c`. Fetched 2026-09-01.

### pmw3610.kicad_sch

- Source repo: https://github.com/siderakb/pmw3610-pcb, file `pmw3610_pcb.kicad_sch`, commit
  `02658835a74c` (branch `main`).
- License: CERN-OHL-P-2.0 — GitHub License field (see `../boards/SOURCES.md`'s
  `pmw3610.kicad_pcb` entry — same repo, matched PCB+schematic pair).
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted).
  Single-sheet, 36 direct symbols, 15 `global_label`.
- SHA-256: `b881c240c13b3836055b416a3a3ac1c15bddf5a1a2f3e27a29fbd4e059b948af`. Fetched 2026-09-01.

### a0.kicad_sch

- Source repo: https://github.com/absmach/a0 (Abstract Machines open hardware), file
  `a0/a0.kicad_sch`, commit `acf4306dd8bd` (branch `main`).
- License: Apache-2.0 — GitHub License field.
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root
  sheet is minimal (0 direct symbols, empty `lib_symbols`), 3 `(sheet ...)` nodes referencing
  child sheets not individually fetched — the smallest schematic file added in this pass
  (2,571 bytes), kept for size-spread diversity alongside the much larger files above.
- SHA-256: `6d387bfe1a0fd78848768cc15f1db2b8de06ae0e2f9d2be445819e4b7c46d4d3`. Fetched 2026-09-01.

### roba_pmw3610.kicad_sch

- Source repo: https://github.com/kumamuk-git/roBa (real open-source split keyboard project),
  file `pcb/pmw3610_breakout_for_roBa/pmw3610_breakout_for_roBa.kicad_sch`, commit
  `69fc34d2996e` (branch `main`).
- License: GPL-3.0 — GitHub License field.
- `(version 20231120)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). Single-sheet, 17 direct symbols, 13 `global_label`.
- SHA-256: `8c806a8ca41db40de4fed455b8f7dae3ae3b651cfc10c8c1838e8e1b571361b6`. Fetched 2026-09-01.

### pxu.kicad_sch

- Source repo: https://github.com/Andr-Zero/PXU, file `KiCad/PXU.kicad_sch`, commit
  `3babf8f81c62` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field.
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root
  has 5 `(sheet ...)` nodes, 0 direct symbols.
- SHA-256: `e8adb284453ff27919893367ec72d9976a48aeeaa864b72c2a37d757b703f3f7`. Fetched 2026-09-01.

### seeed_xiao.kicad_sch

- Source repo: https://github.com/Seeed-Studio/OPL_Kicad_Library (Seeed Studio's official
  open-parts-library KiCad reference symbols/schematics), file `XIAO Family/XIAO.kicad_sch`,
  commit `b0035c51eb03` (branch `master`).
- License: CC-BY-SA-4.0 — GitHub License field.
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted).
  Single-sheet, 68 direct symbols — a real reference/library-style schematic (documents every
  XIAO-family module pin-compatible variant on one sheet), a different genre than the
  populated-product schematics making up the rest of this corpus.
- **Real CRLF (`\r\n`) line endings** — confirmed with `xxd` (`0d0a` after every line), the only
  file in either corpus directory with this property (every other file, `.kicad_pcb` and
  `.kicad_sch` alike, uses bare `\n`); this file was likely exported on Windows. Still round-trips
  byte-exact through this codebase's parser/serializer (verified during this pass), so the parser
  is already CRLF-safe, but this is a real, previously-untested whitespace-determinism fact worth
  flagging for whichever future test exercises that OQ (`docs/plan/phase_01.md` §11 and its
  later-phase equivalents list whitespace determinism as an open question).
- SHA-256: `10d244ed9cf37cfb7598c5cf1448911d6e9e0da758b845e7b84a5275a2a86890`. Fetched 2026-09-01.

### teensy_eth.kicad_sch

- Source repo: https://github.com/sparkfun/SparkFun_Teensy_Ethernet_Adapter, file
  `Hardware/Teensy_Ethernet.kicad_sch`, commit `5cfca1f4c286` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text (see `../boards/SOURCES.md`'s
  `teensy_eth.kicad_pcb` entry — same repo, matched PCB+schematic pair).
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted).
  Single-sheet, 28 direct symbols, 18 `global_label`.
- SHA-256: `f5d345fb2f86f0ddf01c4fd96054a203cd875e75554dd01c2a769ce1ab5f5795`. Fetched 2026-09-01.

### recamera_poe.kicad_sch

- Source repo: https://github.com/Seeed-Studio/OSHW-reCamera-Series (real Seeed Studio open
  hardware camera project), file
  `hardware/recamera-2002/base/b301-poe/PCB/reCamera 2002 POE Board.kicad_sch` (path contains
  spaces — fetched with the path percent-encoded, `%20` for each space, against
  `raw.githubusercontent.com`), commit `b2de0db0f342` (branch `main`).
- License: Apache-2.0 — GitHub License field.
- `(version 20250114)`, `generator_version "9.0"` (real KiCad 9.0, already allowlisted). Root
  has 2 `(sheet ...)` nodes, 0 direct symbols.
- SHA-256: `ffa71db8f849c79ce4b08a2f287bac91736d2c5e440610b0763145eba4eface9`. Fetched 2026-09-01.

### Rejected in this pass

| Candidate | Reason rejected |
| --- | --- |
| adafruit (org-wide code search) | No `.kicad_sch` files found via GitHub code search under the `adafruit` org at all — Adafruit's KiCad projects in this search window published `.kicad_pcb`/Eagle files without a companion schematic in the same repo, or predate KiCad's schematic format entirely. |
| khaosdoctor/kicad-fume-extractor-5v | Same repo rejected on the boards side (see `../boards/SOURCES.md`) — no license file or statement found; its schematic was not pulled in either, for the same reason. |
| Board-Folk/Neptune | Real multi-sheet Z80-based retro-computer hierarchy (`Neptune.kicad_sch` + `z80.kicad_sch`/`cpu.kicad_sch`/`sge.kicad_sch` children) that would have been a strong hierarchy example, but `gh api repos/Board-Folk/Neptune` returns no license (`null`) and no `LICENSE` file was found in the repo — excluded on licensing alone. |
| schlae/cm5-reveng | Real, high-quality Raspberry Pi CM5 reverse-engineering schematics (`WIFI.kicad_sch`, `HDMI.kicad_sch`, `RP1_IO.kicad_sch`, root `CM5RevEng.kicad_sch`) with `bus`/hierarchy content, but no license detected via the GitHub API and no `LICENSE` file found in the repo — excluded on licensing alone, same as the boards-side `nirinium/nirlabsScopeLevel`/`rcls/gpsfreak` rejections. |
| M17-Project/LinHT-hw, LinHT-rf-amp | Already excluded on the boards side for CC-BY-NC-SA-4.0 (NonCommercial clause); not re-checked individually here. |

## Second corpus expansion pass (2026-09-09)

19 additional real, license-verified `.kicad_sch` files added below — all matched pairs with a
PCB counterpart from the same repo/commit, added to `../boards/SOURCES.md`'s "Second corpus
expansion pass" the same day; full provenance (repo URL, commit SHA, license verification method)
lives there and is not repeated in full here. All 19 pass `TestParseSourceRoundTrip`
(`go test ./internal/schview -run TestParseSourceRoundTrip`).

| File | Paired PCB entry | `(version ...)` | Real content note |
| --- | --- | --- | --- |
| `mountaineer.kicad_sch` | `../boards/SOURCES.md`'s `mountaineer.kicad_pcb` | `20230121` (KiCad 7) | 114 symbol instances, single-sheet. |
| `misistemita_a06.kicad_sch` | `misistemita_a06.kicad_pcb` | `20211123` | 2 symbol instances — a small backplate board. |
| `misistemita_a07.kicad_sch` | `misistemita_a07.kicad_pcb` | `20211123` | 28 symbol instances. |
| `misistemita_c12.kicad_sch` | `misistemita_c12.kicad_pcb` | `20211123` | 52 symbol instances. |
| `botek_main.kicad_sch` | `botek_main.kicad_pcb` | `20230121` | 65 symbol instances — mechanical-keyboard main board. |
| `botek_panel.kicad_sch` | `botek_panel.kicad_pcb` | `20250114` (KiCad 9) | 8 symbol instances. |
| `sc14cvmdect.kicad_sch` | `sc14cvmdect.kicad_pcb` | `20250114` | 55 symbol instances. |
| `sc14cvmdect_audio_header.kicad_sch` | `sc14cvmdect_audio_header.kicad_pcb` | `20250114` | 34 symbol instances. |
| `alu_add_sub.kicad_sch` | `alu_add_sub.kicad_pcb` | `20250114` | 7 symbol instances. |
| `alu_main_control.kicad_sch` | `alu_main_control.kicad_pcb` | `20250114` | 4 symbol instances. |
| `alu_main_logic.kicad_sch` | `alu_main_logic.kicad_pcb` | `20250114` | 2 symbol instances. |
| `zynqsom.kicad_sch` | `zynqsom.kicad_pcb` | `20250114` | **21,905 lines**, the largest schematic in this corpus. Zero `(sheet ...)` child nodes despite the source repo containing several other named `.kicad_sch` files (`DDR3L.kicad_sch`, `Ethernet PHY.kicad_sch`, etc., not fetched in this pass) — those read as separate reference documents, not linked hierarchical sheets of this root file; verified directly, not assumed. |
| `openbook_b1.kicad_sch` | `openbook_b1.kicad_pcb` | `20230121` | 139 symbol instances — real e-reader mainboard schematic. |
| `openbook_c1.kicad_sch` | `openbook_c1.kicad_pcb` | `20211123` | 72 symbol instances. |
| `racer.kicad_sch` | `racer.kicad_pcb` | `20250114` | 120 symbol instances. |
| `racer_sensors.kicad_sch` | `racer_sensors.kicad_pcb` | `20231120` | 27 symbol instances. |
| `racer_thumbtroller.kicad_sch` | `racer_thumbtroller.kicad_pcb` | `20231120` | 111 symbol instances. |
| `urchin.kicad_sch` | `urchin.kicad_pcb` | `20211123` | 86 symbol instances — mechanical-keyboard schematic. |
| `eternal_keypad.kicad_sch` | `eternal_keypad.kicad_pcb` | `20211123` | 99 symbol instances. |

SHA-256 for each file: `mountaineer` `a936722f78686d2307307ef96243ba87b0a84ed5803d60acf4750edc6914b7e6`,
`misistemita_a06` `8cc4d78c59437fc6dd3d2190947845cc8df8627bcadbc7e74c79b4d9edf9923b`, `misistemita_a07`
`3ac804b62ced9a68d1634ef0d792ffd435c924a12021f3346f4b1c5960a17368`, `misistemita_c12`
`2b9ffd059e2264604a731f5723434faf2c9083ee55eab85de24f306862155881`, `botek_main`
`b5bc09a26b04b0d75a67464878caafa0018f2b8021e3654dcf772d345b7d780f`, `botek_panel`
`99fd1e33ab7e616d24dad6ddd578dc967268543c0fb9d76bf735aa8930eb4ed2`, `sc14cvmdect`
`d74a947e798e84cf86c219bbd4ead8500ced07b93bebfd200c0c42ba59528300`, `sc14cvmdect_audio_header`
`2ec9f9684377e183255c4391d9b18270faabca406875b6304c66efa3937a622b`, `alu_add_sub`
`b0c3e03517934021c72423031e3a7911984350fc37640738efd0be007c5d23b4`, `alu_main_control`
`75ef5a642c9157065b5fe4ce1c2268e3e6bc01263db76603e5867a753b155e88`, `alu_main_logic`
`5c7a41d5ec92f5737091e277a53e07c5b7151a8c852dffd570582f62381a9e5e`, `zynqsom`
`17415d32fe9136817a849fa370a5983cbe5251111fd3014b647a6024591a1d8e`, `openbook_b1`
`9fef67eae10cee7c8568549b21c4fb3915aa69920c6daae311b97c5b32dfba55`, `openbook_c1`
`ea7d875db64694aaa9de0666cf65fe83eef5842da393f7026e7f48e8fcdfd81b`, `racer`
`de9e2a73787b4a60ce7700baede633622c0113639745c57e12a590483a075a86`, `racer_sensors`
`8f801780efb0805a52e283f546139685a8fd044a6ad0f07c90550d2f968fec35`, `racer_thumbtroller`
`33dce256e106c283a01c23fe2b66815723886fa6c87b4a2503144bc036ed7b5b`, `urchin`
`42996f4fe7c93293030648873d10f6df261faeb1b4e1611a923424fd518a9bb5`, `eternal_keypad`
`4d541911cb7f1bf0662b0b9e7aea60c7121c2104ee5996c62260fa6acfeb4294`.
| M17-Project/rru-rf-hw | Independently checked for this pass (GitHub API returned `NOASSERTION`): its own `LICENSE.txt` is Creative Commons Attribution-NonCommercial-ShareAlike 4.0 International — same NonCommercial clause, excluded on the same grounds. |
