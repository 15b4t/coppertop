# Altium schematic (.SchDoc) corpus sources

Speculative corpus material for a *possible future* Altium importer — no Altium
importer exists in this codebase yet (only EasyEDA is built, see
`backend/testdata/imports/easyeda/SOURCES.md`). This is Track 0 corpus
expansion, sourced ahead of any actual implementation work.

Target was ~5 `.SchDoc` files. **Found and verified: 5.** Altium Designer is
commercial/proprietary software, and real Altium project files published
under a clear open license are genuinely rare — searching turned up
essentially one family of qualifying projects (see "Search notes" below), not
a broad field of candidates.

All 5 files below are real Altium binary compound files, confirmed by:
`file <path>` reporting `Composite Document File V2 Document`, and the first
8 bytes matching the OLE/CFB magic `D0 CF 11 E0 A1 B1 1A E1` (checked via
`xxd -l 8 -p`) — i.e. not an HTML error page saved with the wrong extension.
Downloaded via `raw.githubusercontent.com` pinned to a specific commit SHA
(not a branch head, so these hashes stay reproducible even if the source
repos are updated later).

## LimeSDR-Mini_1v3_01_BlockDiagram.SchDoc

- **Source**: [`myriadrf/LimeSDR-Mini`](https://github.com/myriadrf/LimeSDR-Mini),
  `hardware/1v3/Schematics/01_BlockDiagram.SchDoc`, commit
  `ade9b0663994bb039c69a5e3c7ce05b7ce727cbe` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR Mini — open-source USB 3.0 SDR board (Lime
  Microsystems / Myriad-RF).
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section: "The hardware designs are
  licensed under a Creative Commons Attribution 3.0 Unported licence."
- **SHA-256**: `0c4276d06eb38aae504bdb8e382ffd6d1c661aa58bc6374339f422eacb51d86f`
- **Note**: top-level block-diagram schematic sheet for the 1v3 board
  revision (rev 1v3 is the latest of four hardware revisions in this repo:
  1v0-1v3). 201,728 bytes.

## LimeSDR-PCIe_1v3_01_BlockDiagram.SchDoc

- **Source**: [`myriadrf/LimeSDR-PCIe`](https://github.com/myriadrf/LimeSDR-PCIe),
  `hardware/1v3/EDA/Schematics/01_BlockDiagram.SchDoc`, commit
  `b0b70191b52c477b37b69770c12d45d5bb7047e3` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR PCIe — open-source PCIe-form-factor SDR board
  (Lime Microsystems / Myriad-RF), a distinct board/product from LimeSDR
  Mini and LimeSDR USB above/below, sharing the same publisher and license.
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section (identical wording to
  LimeSDR-Mini's).
- **SHA-256**: `1ec3513703f0d6bf44b4506ffbcc6401ae0bc229151300eeda2c5323f4ee4e4d`
- **Note**: top-level block-diagram sheet for the 1v3 revision. 249,856 bytes.

## LimeSDR-USB_1v4_12_USB3_0_device.SchDoc

- **Source**: [`myriadrf/LimeSDR-USB`](https://github.com/myriadrf/LimeSDR-USB),
  `hardware/plug/1v4/Schematics/12_USB3_0_device.SchDoc`, commit
  `c6ea7cea27b90e94625b8e49b71ee2a10a5345bb` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR USB ("plug" connector variant, hardware rev 1v4) —
  open-source USB 3.0 SDR board, the original LimeSDR product.
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section (identical wording).
- **SHA-256**: `f8e4fcf21ed2315729899856b698c0644537c52ee0a7b1388b0b837601aaad7b`
- **Note**: chosen instead of that project's own block-diagram sheet for
  content variety (all three LimeSDR block diagrams are structurally
  similar) — a real per-subsystem schematic sheet (USB 3.0 device circuitry)
  instead. 1,207,808 bytes, the largest of the five.

## ODriveHardware_v3_Top.SchDoc

- **Source**: [`odriverobotics/ODriveHardware`](https://github.com/odriverobotics/ODriveHardware),
  `v3/Top.SchDoc`, commit `079f30ac58f193226fcc552e4d6ba24553027ee1` (branch
  `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **Project**: ODrive — open-source high-performance BLDC/PMSM motor
  controller (odriverobotics.com). This repo is dedicated to the hardware
  design files, separate from the firmware repo.
- **License**: MIT — `LICENSE` file at repo root, GitHub-detected
  (`license.key == "mit"` via `gh api repos/odriverobotics/ODriveHardware`),
  content confirmed directly: "The MIT License (MIT), Copyright (c) 2016
  Oskar Weigl (madcowswe)".
- **SHA-256**: `a5aef6f5110d21523598d4dc85a8eeaa620d3b0a157b034ce84bf44c94c8090f`
- **Note**: top-level schematic sheet for hardware revision v3 (the repo's
  newer/current design line, alongside the older v2 line below).
  526,848 bytes.

## ODriveHardware_v2_Power.SchDoc

- **Source**: [`odriverobotics/ODriveHardware`](https://github.com/odriverobotics/ODriveHardware),
  `v2/Power.SchDoc`, commit `079f30ac58f193226fcc552e4d6ba24553027ee1`
  (branch `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **Project**: ODrive, same repo/license as above — the older v2 hardware
  design line, a genuinely different board revision (different inverter
  topology; the v2 line even has a separate `Inverter.PcbDoc`, see the PCB
  `SOURCES.md`).
- **License**: MIT, same verification as `ODriveHardware_v3_Top.SchDoc`
  above (single repo-root `LICENSE` file covers both `v2/` and `v3/`).
- **SHA-256**: `4b7da594f1b32775575c353ea3ff5126927f5e793d9142a7f504c8b3ccd749ee`
- **Note**: power-supply subsystem sheet, chosen for content variety versus
  the v3 top sheet above. 398,848 bytes.

## Search notes

Search strategies tried: GitHub/web search combining `.SchDoc`/`.PcbDoc`
extensions with "open hardware" / "open source hardware" / CERN-OHL /
Creative Commons; targeted searches for specific open-hardware
organizations and projects known to publish real design source (not just
Gerbers/PDFs): CERN's Open Hardware Repository, LimeSDR/Myriad-RF, and
ODrive Robotics.

What made this hard: the overwhelming majority of "open hardware + Altium"
search hits are either (a) Altium *library* repos (component libraries, not
board projects — e.g. `mohseniri/Altium-Open-Source-Libraries`), (b) tooling
for parsing/converting Altium files with no actual board content attached
(e.g. `gsuberland/altium_js`), or (c) projects that publish Gerbers/BOM/PDF
schematics but not the underlying Altium source files at all (very common —
most commercial hardware companies that dip into "open" only open the
manufacturing outputs, not the CAD source). The two real hits found
(Myriad-RF's LimeSDR family and ODrive Robotics) both required checking the
actual repository contents and README licensing sections directly — neither
was straightforwardly surfaced as "here is a licensed Altium corpus" by
search alone.

Not pursued further: CERN's own Open Hardware Repository (ohwr.org) — likely
a promising lead for additional real, CERN-OHL-licensed Altium material, but
not checked in this pass; worth a follow-up search if more files are wanted
later.
