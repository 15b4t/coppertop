# EasyEDA PCB corpus sources

Added 2026-09-01, Track 0 (corpus expansion, `docs/ROADMAP.md`) — real
EasyEDA PCB exports, for future cross-platform PCB-import testing work
(the same shape `internal/convert`'s `PCB_IO_MGR.Load(EASYEDA, ...)` path
already exercises against `../AVR-ZIF-programming-socket.json`, which stays
untouched in place — two Go tests hardcode its exact path). This
directory's counterpart, `../schematic/`, holds the same five projects'
schematic exports; see that directory's own `SOURCES.md` for the full
schematic-vs-PCB classification reasoning (mechanical: PCB = top-level
`head.docType == "3"`, no `schematics` wrapper).

Every file below was picked from the same five real, license-confirmed
GitHub repositories as `../schematic/`'s five files — each repo publishes
both a schematic and a PCB EasyEDA JSON export side by side for the same
board — so license verification is identical to the corresponding
schematic-side entry; only the PCB-specific content notes are repeated
here.

## Files

### USBtinyISP-pcb.json

- **Source**: [`julianschuler/USBtinyISP`](https://github.com/julianschuler/USBtinyISP),
  `PCB/EasyEDA-PCB.json` at commit `cf00607e0c26ce446900d8f9b620da74c726b4f1`
  (branch `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **License**: GPL-3.0 (`LICENSE.txt`) — see `../schematic/SOURCES.md`'s
  matching entry for verification detail.
- **SHA-256**: `9c604b1df42ad57f142cf94c13540c831208817f07444652973687795b758cc8`
- **Verified real content**: `head.docType == "3"`, `editorVersion 6.2.43`
  (same editor version as `../AVR-ZIF-programming-socket.json`, a strong
  independent cross-check that both files are genuine same-era EasyEDA
  exports). 183 shape items: 104 tracks, 37 footprints (`LIB~`), 35 vias,
  2 copper-fill zones (`COPPERAREA`), 2 arcs — a small 2-layer USB
  programmer board with real copper pours.

### PaperTapeReader-mainboard-pcb.json

- **Source**: [`dhansel/PaperTapeReader`](https://github.com/dhansel/PaperTapeReader),
  `schematics/mainboard-easyeda-pcb.json` at commit
  `883cac863ef72b89440d03c59b7102ae0f05be48` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: GPL-3.0 (`LICENSE`) — see `../schematic/SOURCES.md`'s
  matching entry.
- **SHA-256**: `03a0478cbbcabbc155bc4c4ddad2306b6e6225aa9ed6ce0fe75901ba95beb0fe`
- **Verified real content**: `head.docType == "3"`, `editorVersion 6.3.22`.
  114 shape items: 54 tracks, 27 footprints, 26 silkscreen/copper text
  items, 4 drilled holes, 2 dimension annotations, no vias or fills — a
  real single/double-sided controller board without a ground pour. The
  repo's two smaller sub-boards (`readerhead-sensor-easyeda-pcb.json`,
  `readerhead-emitter-easyeda-pcb.json`) also exist with the same license
  and were downloaded and validated (94 and comparable shape counts
  respectively) but were **not added** to this corpus — mainboard alone
  keeps this project's schematic/PCB pair 1:1 with the other four projects
  here; they remain available in this repo if a future pass wants
  same-project sub-board variants.

### 3keyecosystem-kbmount-A-pcb.json

- **Source**: [`softplus/3keyecosystem-hw`](https://github.com/softplus/3keyecosystem-hw),
  `kbmount/kbmount-A/easyeda-pcb.json` at commit
  `86e6660bf15133f033d58185a9fdc2d0845a5899` (branch `main`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: Apache-2.0 (`LICENSE`) — see `../schematic/SOURCES.md`'s
  matching entry.
- **SHA-256**: `f276d7bc947187e90189046a3d4873c3fe5c7dae8d5955c7fc6c96b3f83a7790`
- **Verified real content**: `head.docType == "3"`, `editorVersion
  6.4.20.6`. 172 shape items: 74 tracks, 58 vias, 22 footprints, 14 text
  items, 2 copper-fill zones — the densest via count in this set, a real
  keyboard-mount carrier board.

### blot-control-board-pcb.json

- **Source**: [`hackclub/blot`](https://github.com/hackclub/blot),
  `hardware/motor-control-board/circuit/controller/blot-control-board.easyEDA-layout.json`
  at commit `e9b42d98ac458d174299359ebada543a7090c128` (branch `main`),
  fetched 2026-09-01 via `raw.githubusercontent.com`. Note: this repo names
  its PCB export file `...-layout.json`, not `...-pcb.json` like the other
  four projects — confirmed by content inspection (`head.docType == "3"`,
  same PCB document shape) that this is the PCB counterpart to
  `blot-control-board.easyEDA-schematic.json`, just a different filename
  convention from this one repo.
- **License**: MIT (`LICENSE`) — see `../schematic/SOURCES.md`'s matching
  entry.
- **SHA-256**: `a4b170e4979abd000746982b0a6055792195cbfd73b717baedda7de33b07eb48`
- **Verified real content**: `editorVersion 6.5.44`. 98 shape items: 58
  tracks, 19 footprints, 8 text items, 5 vias, 4 arcs — a motor-controller
  board for Hack Club's open-hardware plotter project.

### ESP-Air-Quality-pcb.json

- **Source**: [`connctd/ESP-Air-Quality`](https://github.com/connctd/ESP-Air-Quality),
  `hardware/easyeda-pcb.json` at commit
  `fcdbd7cda53f240fb6969f6b89d6eecbb6c95d4d` (branch `main`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: MIT (`LICENSE`) — see `../schematic/SOURCES.md`'s matching
  entry.
- **SHA-256**: `54920bb1cbd099f16cde6b24dbd159033e600b6291f35f1dc900009331566498`
- **Verified real content**: `head.docType == "3"`, `editorVersion 6.4.31`.
  242 shape items — the largest PCB in this set: 117 tracks, 40 text
  items, 39 vias, 35 footprints, 4 arcs — an ESP32-WROVER-based air-quality
  sensor board, real THT+SMD mix (per the repo's own pinout docs and BOM).

## Second corpus expansion pass (2026-09-09)

4 additional real, license-verified EasyEDA PCB exports, matched pairs with `../schematic/`'s four
new files from this pass — same repos, commits, licenses; see that directory's `SOURCES.md` for the
schematic-side details, not repeated here. All four validated as well-formed JSON with
`head.docType == "3"` and real PCB shape content.

### tiny-blackbox-pcb.json

- Source repo: https://github.com/alexeystn/tiny-blackbox, file `Hardware/EasyEDA/board.json`,
  commit `f1494a93e5cea8dde2f4032a2af9ac2973fdd956` (branch `master`), fetched 2026-09-09.
- License: GPL-3.0 — repo's `LICENSE` file.
- SHA-256: `19cef719ab11ced2526f2ea2ca3e9f02a3964c9fce92d7ecb4e8a6bc5020e242`.
- `editorVersion 6.5.15`. 57 tracks, 20 vias, 16 footprints, 2 copper-fill zones.

### open-gamma-detector-pcb.json

- Source repo: https://github.com/OpenGammaProject/Open-Gamma-Detector, file
  `hardware/PCB_Project_EasyEDA.json`, commit `685173d8091ce5e1a90327eb50320cb20544d778` (branch
  `main`), fetched 2026-09-09.
- License: GPL-3.0 — repo's `LICENSE` file.
- SHA-256: `508e344acb1c6c66fddc16bed6d0d995fa4fa4cc8d148e73b2a298913d1a1df7`.
- `editorVersion 6.5.44`. **The most complex EasyEDA PCB in this corpus**: 208 tracks, 273 vias, 69
  footprints, **34 real arcs** (`ARC~`), 123 `SOLIDREGION` (filled-shape) items, 4 copper-fill
  zones, 7 dimension annotations — a real Geiger-counter board with dense routing.

### nanoels-lcd-pcb.json

- Source repo: https://github.com/kachurovskiy/nanoels, file
  `h2/EasyEDA/NanoElsLcd/PCB_NanoElsLcd.json`, commit `8aa938936bc8e0051c7eb3cf14a173e1f1bc649a`
  (branch `main`), fetched 2026-09-09.
- License: MIT — repo's `LICENSE` file.
- SHA-256: `d28e035c32c648a62688127561dacf756cfdbacdc2fa43d55f8f5d45d334ddff`.
- `editorVersion 6.5.8`. 110 tracks, 3 vias, 28 footprints, 6 drill holes.

### nanoels-h4-pcb.json

- Source repo: same as above, file `h4/pcbs/easyeda/NanoElsH4/PCB_H4.json`, same commit, fetched
  2026-09-09.
- License: MIT — repo's `LICENSE` file (same repo as `nanoels-lcd-pcb.json`).
- SHA-256: `2131a8cfa2e04c776730baac92cccb49fd56163cbd8cb02d2d245fbc1699aafe`.
- `editorVersion 6.5.22`. **673 tracks, 597 vias** — the densest-routed EasyEDA PCB in this corpus,
  136 footprints, 4 real arcs, 4 copper-fill zones.

## Summary

5 of the target 5 PCB-tier files added in the original Track 0 pass, plus 4 more in the 2026-09-09
pass above (9 total, matching `../schematic/`'s 9). All nine have an explicit,
independently-confirmed repository license (2x GPL-3.0, 1x Apache-2.0, 2x
MIT from Track 0; 2x GPL-3.0, 2x MIT from this pass) — identical set of repos as
`../schematic/`, giving nine real,
matched schematic+PCB pairs rather than eighteen unrelated files. Each was
fetched directly via `raw.githubusercontent.com` at a pinned commit and
validated as non-empty, well-formed JSON with `head.docType == "3"` and
real PCB content (tracks/footprints/vias) before being counted — the same
document shape already verified end-to-end (`pcbnew.PCB_IO_MGR.Load`) for
`../AVR-ZIF-programming-socket.json`, though that end-to-end pcbnew load
was not re-run against these files as part of this corpus-only
task.
