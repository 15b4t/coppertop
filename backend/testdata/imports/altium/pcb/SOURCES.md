# Altium PCB (.PcbDoc) corpus sources

Speculative corpus material for a *possible future* Altium importer — no
Altium importer exists in this codebase yet (only EasyEDA is built, see
`backend/testdata/imports/easyeda/SOURCES.md`). This is Track 0 corpus
expansion, sourced ahead of any actual implementation work. See the sibling
`../schematic/SOURCES.md` for the full search-strategy write-up; this file
covers the `.PcbDoc` half of the same search.

Target was ~5 `.PcbDoc` files. **Found and verified: 5.** Same two real,
license-clear open-hardware projects as the schematic corpus (LimeSDR family
and ODrive) — see `../schematic/SOURCES.md`'s "Search notes" for why real,
openly-licensed Altium *source* files (not just Gerbers) are hard to find.

All 5 files below are real Altium binary compound files, confirmed by:
`file <path>` reporting `Composite Document File V2 Document`, and the first
8 bytes matching the OLE/CFB magic `D0 CF 11 E0 A1 B1 1A E1` (checked via
`xxd -l 8 -p`) — i.e. not an HTML error page saved with the wrong extension.
Downloaded via `raw.githubusercontent.com` pinned to a specific commit SHA
(not a branch head, so these hashes stay reproducible even if the source
repos are updated later).

## LimeSDR-Mini_1v3_Rounded.PcbDoc

- **Source**: [`myriadrf/LimeSDR-Mini`](https://github.com/myriadrf/LimeSDR-Mini),
  `hardware/1v3/PCB/LimeSDR_Mini_1v3_Rounded.PcbDoc`, commit
  `ade9b0663994bb039c69a5e3c7ce05b7ce727cbe` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR Mini — open-source USB 3.0 SDR board.
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section.
- **SHA-256**: `9fbf2325dca7b7bf65ca88079dd6b286753f4f6845f189173e849f6dad7d5e60`
- **Note**: full board layout for the 1v3 revision (the repo also has an
  `_old` and a panelized `_panel` variant of this same board in the same
  folder — this is the primary/current one). 10,406,400 bytes.

## LimeSDR-PCIe_1v3.PcbDoc

- **Source**: [`myriadrf/LimeSDR-PCIe`](https://github.com/myriadrf/LimeSDR-PCIe),
  `hardware/1v3/EDA/PCB/LimeSDR-PCIe_1v3.PcbDoc`, commit
  `b0b70191b52c477b37b69770c12d45d5bb7047e3` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR PCIe — open-source PCIe-form-factor SDR board, a
  distinct board/product from LimeSDR Mini and LimeSDR USB, same publisher
  and license.
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section.
- **SHA-256**: `71831f8bbb23cb6540898b4761fd096940173a4e0f02c4191dc6c6941ad9415a`
- **Note**: full board layout for the 1v3 revision. 24,186,368 bytes — the
  largest file in this corpus, a genuinely complex multi-layer RF board.

## LimeSDR-USB_1v4.PcbDoc

- **Source**: [`myriadrf/LimeSDR-USB`](https://github.com/myriadrf/LimeSDR-USB),
  `hardware/plug/1v4/PCB/LimeSDR-USB_1v4.PcbDoc`, commit
  `c6ea7cea27b90e94625b8e49b71ee2a10a5345bb` (branch `master`), fetched
  2026-09-01 via `raw.githubusercontent.com`.
- **Project**: LimeSDR USB ("plug" connector variant, hardware rev 1v4) —
  the original LimeSDR product.
- **License**: Creative Commons Attribution 3.0 Unported — verified in this
  repo's own `README.md`, "Licensing" section.
- **SHA-256**: `3c6ea277bd5c1f2e77a91805f8f3057561df09b751b9e519754697cff063bacb`
- **Note**: full board layout, "plug" antenna-connector variant (the repo
  also has a "socket" connector variant at the same 1v4 revision, not
  pulled in — one representative file per board was enough for corpus
  variety). 24,659,456 bytes.

## ODriveHardware_v3_PCB.PcbDoc

- **Source**: [`odriverobotics/ODriveHardware`](https://github.com/odriverobotics/ODriveHardware),
  `v3/PCB.PcbDoc`, commit `079f30ac58f193226fcc552e4d6ba24553027ee1` (branch
  `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **Project**: ODrive — open-source high-performance BLDC/PMSM motor
  controller, hardware revision v3 (the newer/current design line).
- **License**: MIT — `LICENSE` file at repo root, GitHub-detected
  (`license.key == "mit"`), content confirmed directly: "The MIT License
  (MIT), Copyright (c) 2016 Oskar Weigl (madcowswe)".
- **SHA-256**: `1b48867544751a9cf908056efe6c2180d86b6ebc7f2a715f8c1368a5a239d37f`
- **Note**: full board layout for the v3 design line. 3,760,128 bytes — the
  smallest `.PcbDoc` in this corpus, useful as a faster/lighter fixture.

## ODriveHardware_v2_Inverter.PcbDoc

- **Source**: [`odriverobotics/ODriveHardware`](https://github.com/odriverobotics/ODriveHardware),
  `v2/Inverter.PcbDoc`, commit `079f30ac58f193226fcc552e4d6ba24553027ee1`
  (branch `master`), fetched 2026-09-01 via `raw.githubusercontent.com`.
- **Project**: ODrive, same repo/license as above — the older v2 hardware
  design line, a genuinely different board (different inverter topology
  from v3; the repo also has an `Inverter45attempt.PcbDoc` alternate layout
  in the same `v2/` folder, not pulled in).
- **License**: MIT, same verification as `ODriveHardware_v3_PCB.PcbDoc`
  above (single repo-root `LICENSE` file covers both `v2/` and `v3/`).
- **SHA-256**: `3c6dd0010d2766d46267749f4841b2514b87e243021ff07958bce8469c5d138f`
- **Note**: 4,148,810 bytes.

## Search notes

See `../schematic/SOURCES.md`'s "Search notes" section — the search was run
once, covering both file types, and the same two projects (and the same
difficulties finding them) apply to both halves of this corpus.
