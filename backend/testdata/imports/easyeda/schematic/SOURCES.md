# EasyEDA schematic corpus sources

Added 2026-09-01, Track 0 (corpus expansion, `docs/ROADMAP.md`) — real EasyEDA
schematic exports, for future cross-platform schematic-import work. This
directory's counterpart, `../pcb/`, holds the same five projects' PCB
exports; see that directory's own `SOURCES.md` for the PCB side. The
existing `../AVR-ZIF-programming-socket.json` (one level up) is untouched —
two Go tests hardcode its exact path.

## Classifying schematic vs. PCB

Every project below was exported from EasyEDA as **two separate documents**,
not one bundled file — this is the real shape EasyEDA produces (confirmed
against every file in this corpus, not assumed from documentation):

- A **schematic** export's top level has `editorVersion`, a top-level
  `docType` of `"5"` (a project-level wrapper), and a `schematics` array —
  one entry per sheet, each with its own `docType: "1"` and a `dataStr`
  field holding the actual sheet content (component symbols (`LIB~`),
  wires (`W~`), junctions (`J~`), etc.). Two real, distinct sub-shapes
  turned up for `dataStr` itself: a semicolon/`#@$`-delimited raw string
  (older editor versions — `PaperTapeReader-mainboard-schematic.json`,
  `USBtinyISP-schematic.json`) or an already-parsed nested JSON object with
  its own `head`/`canvas`/`shape` (newer versions — the other three files
  here). Both are real, unmodified EasyEDA output; this codebase's future
  schematic importer will need to handle both shapes.
- A **PCB** export's top level has `head.docType: "3"` directly, plus
  `canvas`, `shape` (a flat array of `TRACK~`/`VIA~`/`LIB~`(footprint)/
  `TEXT~`/etc. items), `layers`, `DRCRULE`, and no `schematics` wrapper at
  all — this matches `../AVR-ZIF-programming-socket.json` exactly (also
  `docType: "3"`).

So classification here was mechanical, not judgment-based: a file is
"schematic" if its top-level `docType` is `"5"` (project/schematic wrapper)
and "PCB" if `head.docType` is `"3"`.

## Files

All five projects were found by GitHub code search for the filename
patterns `EasyEDA-Schematic.json` / `easyeda-schematic.json` (the
naming convention `julianschuler/AVR-ZIF-programming-socket` also uses for
its already-corpus PCB file), then checked for an explicit repository
license before being counted. Each project below also has a matching PCB
export, placed in `../pcb/` with a parallel filename.

### USBtinyISP-schematic.json

- **Source**: [`julianschuler/USBtinyISP`](https://github.com/julianschuler/USBtinyISP),
  `PCB/EasyEDA-Schematic.json` at commit `cf00607e0c26ce446900d8f9b620da74c726b4f1`
  (branch `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **License**: GPL-3.0 (`LICENSE.txt`, GNU GPLv3) — confirmed both via
  `gh api repos/julianschuler/USBtinyISP/license` (`spdx_id: GPL-3.0`) and
  the repo's own README ("This project is licensed under GNU GPLv3, see
  `LICENSE.txt`"). Same author/license family as the existing
  AVR-ZIF-programming-socket.json fixture, but a distinct project (a
  USBtinyISP AVR programmer, not the AVR ZIF socket).
- **SHA-256**: `904d0492553fa346f8a9415c3068f512c2e8b15d0dbf4b3dc8ebfee151c2cc9c`
- **Content**: project title "USBtinyISP v1.3", one sheet ("USBtinyISP"),
  `editorVersion 6.2.34`, `dataStr` is the raw-string variant (340
  `#@$`-delimited shape segments — symbols, wires, labels for a small
  USB-to-ISP programmer schematic). Real, complete, non-trivial single-sheet
  design — classified schematic per the `docType: "5"` rule above.

### PaperTapeReader-mainboard-schematic.json

- **Source**: [`dhansel/PaperTapeReader`](https://github.com/dhansel/PaperTapeReader),
  `schematics/mainboard-easyeda-schematic.json` at commit
  `883cac863ef72b89440d03c59b7102ae0f05be48` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: GPL-3.0 (`LICENSE`, GNU GPLv3) — confirmed via
  `gh api repos/dhansel/PaperTapeReader/license` (`spdx_id: GPL-3.0`); no
  repo-root README license section, but the LICENSE file covers the whole
  repository, same standard already applied to the existing
  AVR-ZIF-programming-socket.json fixture.
- **SHA-256**: `2a0b46fea89093d00bcc2afbdfc5c89884fc7dd645751fb8bd4337f339ea3ec7`
- **Content**: project title "TapeReaderBoard", one sheet, `editorVersion
  6.3.22`, `dataStr` is the raw-string variant (275 segments). This repo
  also has two smaller sub-boards (`readerhead-sensor`, `readerhead-emitter`)
  but **only as PCB exports** — no matching schematic JSON exists for
  either in the repo (checked: their directory only has `-pcb.json` and
  `.pdf` schematics, no `-schematic.json`) — so only the mainboard pair was
  usable here.

### 3keyecosystem-kbmount-A-schematic.json

- **Source**: [`softplus/3keyecosystem-hw`](https://github.com/softplus/3keyecosystem-hw),
  `kbmount/kbmount-A/easyeda-schematic.json` at commit
  `86e6660bf15133f033d58185a9fdc2d0845a5899` (branch `main`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: Apache-2.0 (`LICENSE`) — confirmed via
  `gh api repos/softplus/3keyecosystem-hw/license` (`spdx_id: Apache-2.0`)
  and the README ("License: Apache 2.0"). This repo hosts several small
  keyboard-accessory PCBs; `kbmount-A` (a keyboard mounting-plate board)
  was picked over the smaller `2key`/`4key` variants in the same repo for
  being the most complex real example found there.
- **SHA-256**: `1c1cd511e39dc6c1f077a0ff18589ec46c2ed536396fee56ced49c478b2fc442`
- **Content**: project title "kb-mounter-02A", one sheet ("kbmount-02A"),
  `dataStr` is the nested-object variant (210 shape items: 86 wires, 77
  symbol-field texts, 23 symbols, 12 junctions, 8 rectangles/frame items).

### blot-control-board-schematic.json

- **Source**: [`hackclub/blot`](https://github.com/hackclub/blot),
  `hardware/motor-control-board/circuit/controller/blot-control-board.easyEDA-schematic.json`
  at commit `e9b42d98ac458d174299359ebada543a7090c128` (branch `main`),
  fetched 2026-09-01 via `raw.githubusercontent.com`.
- **License**: MIT (`LICENSE`, Copyright (c) 2023 Hack Club) — confirmed
  via `gh api repos/hackclub/blot/license` (`spdx_id: MIT`) and the
  README's own License section ("The Hack Club Blot is open source and
  licensed under the MIT License").
- **SHA-256**: `a0bbfaa03be1d145562d2034f5cfbc098130ce01def72987bdba8227acfb561a`
- **Content**: project title "blot-control-v2-no-headers", one sheet,
  `dataStr` nested-object variant (188 shape items: 102 symbol-field texts,
  38 junctions, 26 symbols, 21 wires) — a motor-controller board schematic
  from Hack Club's open-hardware plotter/drawing-robot project.

### ESP-Air-Quality-schematic.json

- **Source**: [`connctd/ESP-Air-Quality`](https://github.com/connctd/ESP-Air-Quality),
  `hardware/easyeda-schematic.json` at commit
  `fcdbd7cda53f240fb6969f6b89d6eecbb6c95d4d` (branch `main`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **License**: MIT (`LICENSE`, Copyright (c) 2022 IoT connctd GmbH) —
  confirmed via `gh api repos/connctd/ESP-Air-Quality/license`
  (`spdx_id: MIT`).
- **SHA-256**: `367d8e01ef1909f8f5d4a880bb0cf060095dea748503279bc650af8b823925ca`
- **Content**: project title "Demonstrator", one sheet, `dataStr`
  nested-object variant, and the largest/most complex schematic in this
  set (320 shape items: 139 wires, 93 symbol-field texts, 38 junctions, 36
  symbols, 7 rectangles, 7 plain texts) — an ESP32-based air-quality sensor
  board with a meaningfully dense net topology.

## Summary

5 of the target 5 schematic-tier files added. All five have an explicit,
independently-confirmed repository license (2x GPL-3.0, 1x Apache-2.0, 2x
MIT) and were fetched directly from the source repository via
`raw.githubusercontent.com` at a pinned commit, then validated as
non-empty, well-formed JSON with real schematic content (symbols, wires,
junctions) before being counted.
