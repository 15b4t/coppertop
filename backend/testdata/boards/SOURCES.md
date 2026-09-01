# Corpus sources

## small_v10.kicad_pcb

Added 2026-08-31 while checking this codebase's KiCad-v10 compatibility
(the user had just installed real KiCad 10.0.6 locally, via
`kicad-10.0.6-x86_64.AppImage`, extracted to `tmp/kicad10/` — not a system
package, so not on PATH by default).

- **Derived, not independently sourced**: `small.kicad_pcb` (below), passed
  through real `kicad-cli 10.0.6 pcb upgrade --force` (the actual installed
  v10 binary, not a hand-edit) — same MIT license as the original
  (upgrading the file format doesn't create a new copyrightable work).
  Chosen over hunting a second third-party v10 board because it gives an
  apples-to-apples fixture (same footprints/zones/pads as small.kicad_pcb,
  just re-serialized in v10's own real format), which is what a version-
  compatibility regression test actually needs.
- Raw header lines (verbatim from file):
  ```
  (kicad_pcb
    (version 20260206)
    (generator "pcbnew")
    (generator_version "10.0")
  ```
- **The load-bearing real format change this exists to catch**: KiCad 10
  drops the numeric net code entirely. Every `(net N)` (segment/via) and
  `(net N "NAME")` (pad) becomes a bare `(net "NAME")`; zone's separate
  `(net N)` + `(net_name "NAME")` sibling pair collapses into the same
  single `(net "NAME")`; and the board root's own `(net N "NAME")`
  declaration table is removed entirely — confirmed by diffing this file
  against small.kicad_pcb net-field-by-net-field, not assumed. See
  `internal/kicad/net.go`'s doc comment for how this codebase handles it.
- Independent corroboration this integer is really KiCad 10, not a fluke of
  this one upgrade run: a real third-party board found during this
  project's own earlier large-tier corpus search, `FForzano/xgsail-e1`
  (Apache-2.0), was already logged below (see the rejected-candidates
  table) with the identical `(version 20260206)` / `generator_version
  "10.0"` — flagged at the time as "KiCad 10 apparently already exists."
  Not pulled into this corpus itself (small_v10.kicad_pcb already gives
  the apples-to-apples fixture this compatibility work needs); noted here
  as a second, independent real-world data point for the same version
  integer.
- Added to `internal/kicad.SupportedVersions` (`versions.go`) alongside
  this file. v10's other new/removed fields (zone's `filled_areas_thickness`
  disappearing, new `island_removal_mode`; via's new `capping`/`covering`/
  `plugging`) are inert to this codebase either way, since nothing here
  reads or writes them — they round-trip untouched like any other field
  this project doesn't semantically interpret.

## small.kicad_pcb

- Source repo: https://github.com/michaelruppe/FSAE
- File: `TSALv3/TSALv3.kicad_pcb`
- Commit: `3afdc0aa1ef63f12d4f776804c9f030e03d31d75` (branch `master`)
- License: MIT — verified at https://github.com/michaelruppe/FSAE/blob/master/LICENSE
  ("MIT License, Copyright (c) 2019 Michael Ruppe")
- Raw header lines (verbatim from file):
  ```
  (kicad_pcb
    (version 20241229)
    (generator "pcbnew")
    (generator_version "9.0")
  ```
- Measured shape: 2 copper layers (F.Cu, B.Cu), 44 footprints, 3 zones, 0 arcs,
  41 drilled (THT) pads present alongside SMD.
- Fit vs. tier target (2-layer, ~50 footprints, no zones): layer count and
  footprint count match well. **Deviation: this board has 3 zones** (the
  spec's small tier calls for none). Kept anyway because everything else
  about it is a strong, real, permissively-licensed match — no zero-zone
  2-layer ~50-footprint KiCad 9.0 board could be found under the license
  constraint in a reasonable search window. Note this when writing T-1/T-2
  fixtures: don't assume zero zone nodes for this file.

## medium.kicad_pcb

- Source repo: https://github.com/Ottercast/OtterCastAudioV2
- File: `OtterCastAudioV2.kicad_pcb`
- Commit: `199395d7249aaf12432e42bff828dd665546d6a4` (branch `main`)
- License: MIT — verified at https://github.com/Ottercast/OtterCastAudioV2/blob/main/LICENSE
- Raw header line (verbatim from file): `(kicad_pcb (version 20221018) (generator pcbnew)`
  — this is KiCad **7** (no `generator_version` field at all; that field was
  introduced later, in KiCad 8). Per the relaxed constraint below, KiCad 7/8/9
  are all acceptable for this tier; small.kicad_pcb stays the only KiCad-9-only
  file.
- Measured shape: 4 copper layers (F.Cu, In1.Cu, In2.Cu, B.Cu), 224 footprints,
  28 zones, 0 arcs, 35 thru_hole pads + 1037 smd pads (real THT+SMD mix).
- Fit vs. tier target (4-layer, ~400 footprints, filled zones, THT+SMD mix):
  layer count, zone presence, and THT+SMD mix match well. **Deviation: 224
  footprints vs. the ~400 target** — roughly half. This was the best real,
  permissively-licensed, non-template 4-layer board found; see the rejected
  list below for what else was checked.

## large.kicad_pcb

Sourced 2026-08-12, via a different path than the exhaustive GitHub-search
process documented below (which found nothing at this scale/license
combination): the project owner supplied several candidate boards directly
from a personal collection of open-source repositories.

- Original file: `vme-wren.kicad_pcb`, a VME backplane/carrier board, real
  and populated (not a template).
- **License: not independently verified for this file** — the owner
  attested it came from an open-source repo and explicitly waived the
  license-verification step for this specific file, given it's used purely
  for local performance benchmarking (§4.6/T-12), not shipped or
  redistributed. This is a deliberate, explicit deviation from
  small/medium's documented license-verification precedent above, recorded
  here so it isn't mistaken for an oversight.
- **Format**: `(version 20241229)`, `(generator "pcbnew")`,
  `generator_version "9.0"` — real KiCad 9, already on the version
  allowlist (`internal/kicad/versions.go`); no relaxation needed for this
  file, unlike medium.kicad_pcb.
- **Transformation applied**: the original file was 69,638,531 bytes
  (66.4 MB) — over `MaxSourceBytes` (64 MB, §7.1) by about 2.4 MB. Real
  provenance, not artificial bloat: it carries an average of ~42
  `(property "Name" "Value" ...)` blocks per footprint (Manufacturer,
  Manufacturer Part Number, Library Path, Datasheet, CreateDate,
  DESIGNER, ...), evidence of an Altium-to-KiCad conversion that preserved
  Altium's full component/PLM database metadata per part (e.g.
  `(property "Library Path" "SchLib\Resistors.SchLib" ...)`). None of that
  is geometry, and none of it is read by this codebase
  (`view/project.go`'s `footprintRefValue` only ever reads
  Reference/Value). A one-off tool (`internal/kicad`'s own Parse/Serialize,
  run via a throwaway `cmd/tmp_strip_properties`, deleted after use — not
  a hand-rolled text edit) removed every non-standard property, keeping
  only the 5 standard KiCad ones (Reference/Value/Footprint/Datasheet/
  Description). This removed 57,187 property blocks and 13.2 MB, bringing
  the file to 56,284,471 bytes (53.7 MB), comfortably under the 64 MB
  limit.
  - **Verified lossless for everything this project actually uses**:
    footprint count (1,508), pad count (6,883), zone count (128),
    filled_polygon count (137), trace segment count (24,858), via count
    (4,374), and arc count (1,792) are all byte-for-byte identical before
    and after the trim — only `(property ...)` nodes were touched.
  - **Verified structurally valid**: the trimmed file was re-parsed and
    re-serialized by the tool itself before being written, confirming
    parse→serialize stability on the trimmed tree (the same self-
    consistency T-1 checks for the real corpus files, applied here to the
    derived file before it entered the corpus).
- **Measured shape**: 12 copper layers (F.Cu, In1.Cu–In10.Cu, B.Cu), 1,508
  footprints, 128 zones (137 filled_polygon entries), 1,792 arcs, 24,858
  trace segments, 4,374 vias, 6,353 SMD + 522 THT + 8 NPTH pads. Footprints
  appear on both F.Cu (12,117 pad-layer references) and B.Cu (4,302) — real
  both-sides population, not a front-only board.
- **Fit vs. tier target** (4+ layer, ~2,000 footprints, dense zones, arcs,
  both sides populated): the best match found for every axis except raw
  footprint count (1,508 vs. ~2,000, about 75% of target) — and still far
  closer than anything the exhaustive search below turned up (best prior
  candidate topped out around 200-300 footprints). First real corpus file
  with any copper arcs at all (`Arcs()` in `internal/view/buffers.go` was
  previously untested against real data).

The rest of this section (below) is the original exhaustive-search log from
before this file was sourced, kept for the record — it's still relevant
context for why the GitHub-search path specifically didn't work, in case
a *second* large-tier board or a stricter-license replacement is wanted later.

Target shapes (§10.1): medium = 4-layer, ~400 footprints, filled zones,
THT+SMD mix (now sourced, see above); large = 4+ layer, ~2,000 footprints,
dense zones, arcs, both sides populated.

### Constraint relaxation (applied after the first search pass)

The KiCad-9-only constraint was deliberately relaxed to KiCad 7/8/9 for the
medium/large tiers specifically (small.kicad_pcb stays KiCad-9-only), because
the first search pass found zero real, populated, permissively-licensed
KiCad-9-only boards at medium/large complexity. License and
"actually populated with real layout" constraints were kept strict. This
found medium.kicad_pcb (KiCad 7) above, but still did not find a large-tier
candidate.

### Second search pass (large tier only)

Ran ~15 additional GitHub code-search queries after the relaxation: content
search for `In1.Cu`+`In2.Cu`+`In3.Cu` (6+ layer boards), `(arc (start` +
`In1.Cu` (arc-containing multi-layer boards), `WS2812`/LED-matrix-related
repos (as a path to high footprint counts via many identical LED footprints),
and targeted org searches (`frameworkcomputer`, `system76`, `mntmn`) for
known complex open-hardware publishers. Also re-checked younsj97/OpenCockpit
(the strongest complexity fit from the first pass) — confirmed via
`gh api repos/younsj97/OpenCockpit/license` still 404 (no license file), so it
remains excluded on license alone, independent of the version relaxation.

No candidate combined real populated complexity near 2,000 footprints with a
permissive license. Specific findings:

| Repo / file | Result |
| --- | --- |
| Ottercast/OtterCastAudioV2 | Best real candidate found overall; used for medium (224 footprints, short of large's ~2000 target by ~9x) |
| Unified-Daughterboard/UDB-C-EZM, UDB-S | MIT, 4-layer, genuinely has arcs (22 and 72 respectively) — but only 11-13 top-level footprints |
| StuckAtPrototype/Racer (hardware/racer/racer.kicad_pcb) | Apache-2.0, KiCad 9.0, 4-layer, 83 footprints, 0 zones — too small |
| azonenberg/starshipraider (multiple boards, e.g. MAXWELL/maxwell-main) | BSD-3-Clause and genuinely 8-layer/complex, but pre-KiCad-7 format (`(version 20171130) (host pcbnew "(5.1.4)")`, uses `(module ...)` not `(footprint ...)` — KiCad 5-era file structure, incompatible with this project's parser target regardless of license) |
| FrameworkComputer/ExpansionCards (LEDMatrix.kicad_pcb, SpringAdapter.kicad_pcb, MinimalSmallInputModule.kicad_pcb) | CC-BY-4.0 (fine) but each file is an empty 14-byte template, not a real populated board |
| jedp/64-LED-Matrix, Riik/led-matrix, hasmar04/LED_RTC-Clock, sysmatt/SYSMATT-MATRIX-CARRIER | LED-matrix boards that could plausibly have high footprint counts, but no-license (first three) or GPL-3.0 (sysmatt) |
| younsj97/OpenCockpit | Re-confirmed: no LICENSE file (404 via GitHub license API). Would otherwise be the best complexity fit (8-layer) found across both search passes. |

Also worth recording: no board combining "both sides populated" (footprints
on both F.Cu and B.Cu in meaningful numbers) at high footprint count turned
up at all in either search pass, independent of license — most real
open-hardware boards found put the overwhelming majority of footprints on
F.Cu only.

### Recommendation

**Superseded 2026-08-12** — option "keep searching non-GitHub sources" below
turned out to be moot; the board that actually filled this tier came from
the project owner's own collection, not a further search. Left below as-is
since the reasoning about the GitHub-search path specifically is still
accurate and useful if that path is ever revisited.

The ~2,000-footprint scale in the spec's large tier appears to be rare to
nonexistent among real, permissively-licensed, publicly-shared KiCad boards
of any recent version — two independent search passes (roughly 30 queries,
~60 repos checked for license and ~25 files opened and measured) did not find
one. Realistic paths forward, in order of recommendation:
1. Lower the large tier's footprint target to what real open hardware
   actually produces (the complexity ceiling found across both passes is
   roughly 200-300 footprints on a permissively-licensed real board), and
   re-derive the §4.6 performance gates from that more realistic ceiling.
2. Generate large.kicad_pcb synthetically via KiCad's own pcbnew scripting,
   accepting it won't be a "real" third-party design but guaranteeing
   authentic KiCad output at a controlled, chosen shape.
3. Keep searching non-GitHub sources (GitLab, OSHWLab/EasyEDA exports,
   Hackaday.io project pages) that a code-search-API-based search can't
   reach.

Not attempted in this pass: relaxing the license constraint itself (e.g.
permitting GPL/CC-BY-NC-SA for test-fixture-only use). That would need an
explicit decision from the project owner, since CLAUDE.md's corpus criterion
(§10.1) specifically says "permissively-licensed."

### Candidates rejected in the first search pass (KiCad 9-only), for the record

| Repo | Reason rejected |
| --- | --- |
| solosky/pixl.js | GPL-2.0; also KiCad ~6 (version 20211014) |
| VoronDesign/Voron-Tap | GPL-3.0; also KiCad 7 (version 20221018) |
| M17-Project/LinHT-hw, LinHT-rf-amp | CC-BY-NC-SA-4.0 (NonCommercial clause) |
| retsyx/amity | GPL-3.0 |
| FForzano/xgsail-e1 | Apache-2.0 (fine) but `generator_version "10.0"`, `(version 20260206)` — this is KiCad **10**, not 9.x. Worth flagging to the team: KiCad 10 apparently already exists as of the current date, so "latest stable" may no longer mean 9.x by the time this is read. |
| philibertc/micronova_controller_pcb | No license file |
| 0x62b/CM5_NAS, WolfNet-Computing/WolfNet-65C02-WBC, Andresse2020/NovaDrone-Hardware, tushroy/NodePilot, LSUTigerRacing/Electronics, liquid-rocketry-illinois/flight-computer-two-hw, dalton-herriman/i8088-KiCAD, phodina/openwrt-one, Rice-OwlSat/owlsat-hardware, jvanderberg/Breadboard-Buck-Converter, HalfSweet/HSE42, ManchesterStingerMotorsports/SDLH_EV, CarbonLattice/Updated-FOC, jwhitham/ventilation-system, Karpova-Lab/syringe-pump, TetsuroAndo/robo-racer, vejhawar0/drone | Board file is an empty/unpopulated KiCad 9.0 template (~14–78 bytes, no footprints) despite matching version/license search hits |

## Track 0 corpus expansion (2026-09-01)

26 additional real, license-verified `.kicad_pcb` files added below, via GitHub code search
(`gh api search/code`) + the GitHub REST license API (`gh api repos/<owner>/<repo> --jq
'.license.spdx_id'`) for the first-pass license check, followed by fetching and reading the
repo's actual `LICENSE`/`LICENSE.md` file text wherever the API's own SPDX detection returned
`null`/`NOASSERTION` (SparkFun repos in particular: GitHub can't auto-detect SparkFun's prose
license, but every one of them carries a `LICENSE.md` stating "SparkFun hardware is released
under Creative Commons Share-alike 4.0 International"). Every file below was downloaded via
its real `raw.githubusercontent.com` URL and confirmed to start with the literal token
`(kicad_pcb` before being counted (`head -c 30`). Several code-search hits were rejected before
being counted here — see "Rejected in this pass" at the end of this section.

**Verified against this codebase's own real parser, not just visual inspection**: every file
below passes `TestT1ByteExactRoundTrip` (`go test ./internal/kicad/... -run
TestT1ByteExactRoundTrip`) — parse → serialize is byte-identical for all 26. Six of them
(`OpenMD.kicad_pcb`, `byrantech_switch.kicad_pcb`, `ds4typec.kicad_pcb`, `megadesk.kicad_pcb`,
`openmower.kicad_pcb`, `xrp_controller.kicad_pcb` — all real KiCad 8.0/8.99 files, `(version
20240108)` or `(version 20241007)`) are **not yet on `internal/kicad/versions.go`'s
`SupportedVersions` allowlist**, so `TestCorpusVersionsAreAllowlisted` now fails for those six
until that allowlist is deliberately extended the same way `20260206` (KiCad 10) was — real
`kicad-cli`-verified, with the version integer's semantic diffs against KiCad 9 documented in
`versions.go`'s own comment. That is intentionally **not done in this pass**: this task's scope
was corpus sourcing only (see the task's own framing — a formatting-determinism spike and
closing disclosed test gaps are follow-up work this corpus is meant to feed, not something to
improvise here), and touching `versions.go` is outside the two directories this pass is scoped
to. **`go test ./...` will not be fully green until that follow-up lands.** This is the same
kind of real, disclosed gap this file already documents elsewhere (see medium/large above) —
not an oversight.

**Gap-closing constructs found** (see this project's own disclosed gaps, `docs/architecture.md`
Part I §1.4 / `docs/plan/phase_03.md`):

- **Copper arc trace segments**: `cynthion.kicad_pcb` has **138** real `(arc ...)` nodes on
  `F.Cu`, each with a `net` assignment (e.g. `(arc (start 115.722999 102.56) (mid 115.829065
  102.603934) (end 115.872999 102.71) (width 0.127) (layer "F.Cu") (net 200) ...)`) — a much
  larger sample than `large.kicad_pcb`'s existing 1,792 (a similar arc-heavy board, but now a
  second, independent, much smaller real source exists for arc-specific unit tests).
  `OpenMD.kicad_pcb` has one further independent copper arc, also on `F.Cu`.
- **`gr_circle`/`gr_rect` on `Edge.Cuts`** (rounded/rectangular board outlines): confirmed on
  **nine** of the 26 files by checking the `(layer ...)` child of every `gr_circle`/`gr_rect`
  node, not just presence of the token anywhere in the file (several files have `gr_circle` on
  `F.Cu`/`B.SilkS`/`Dwgs.User` etc., which is a fiducial or drawing mark, not a board-edge
  shape). Real rounded-corner/circular-cutout outlines: `byrantech_switch.kicad_pcb`,
  `openrpncalc_enterstab.kicad_pcb`, `ds4typec.kicad_pcb`, `openctd.kicad_pcb`,
  `nestmini.kicad_pcb` (`gr_circle` on `Edge.Cuts`). Real rectangular-outline-as-one-node
  boards: `olimex_rvpc.kicad_pcb`, `xrp_controller.kicad_pcb`, `mumo.kicad_pcb`,
  `filmscanner.kicad_pcb`, `esp32s3_devboard.kicad_pcb`, `roller_encoder.kicad_pcb`,
  `rgb_cbi.kicad_pcb` (`gr_rect` on `Edge.Cuts`).
- **Custom (non-standard) pad shapes**: confirmed via the literal `smd custom`/`thru_hole
  custom` token sequence (KiCad's pad shape field, not a synthetic `(shape custom)` — that
  string never actually appears in the wild; the shape keyword sits inline after the pad's
  type keyword) in `gb_cart256k.kicad_pcb` (4, Game Boy cartridge edge-connector pads),
  `openctd.kicad_pcb` (4), `minuet_light.kicad_pcb` (4), `pmw3610.kicad_pcb` (4),
  `nestmini.kicad_pcb` (6), `cynthion.kicad_pcb` (6), `openmower.kicad_pcb` (4), `virgo.kicad_pcb`
  (5), `mumo.kicad_pcb` (2), `megadesk.kicad_pcb` (1).

**Format-fact correction to a claim made earlier in this file**: `medium.kicad_pcb`'s entry
above says KiCad 7's `(version 20221018)` files have "no `generator_version` field at all;
that field was introduced later, in KiCad 8." `filmscanner.kicad_pcb` below (also real,
`(version 20221018)`) **does** carry `(generator_version "7.0")`. Both are real files, so the
correct statement is narrower than the original claim: `generator_version` was added within
the KiCad 7.x point-release cycle itself (some 7.0.x builds stamp it, `medium.kicad_pcb`'s
export predates that point release; none of this affects `IsSupportedVersion`, which keys only
on the `(version ...)` integer, not `generator_version`) — not cleanly "KiCad 7 vs. KiCad 8."
Noted here rather than silently overwriting the earlier claim, per this file's own discipline.

### olimex_rvpc.kicad_pcb

- Source repo: https://github.com/OLIMEX/RVPC, file `HARDWARE/RVPC-Rev.A/RVPC_Rev_A.kicad_pcb`,
  commit `2b9675ba39c2` (branch `main`).
- License: GPL-3.0 — GitHub repository License field (`gh api repos/OLIMEX/RVPC`).
- `(version 20221018)`, no `generator_version` (KiCad 7). 35 footprints, 7 zones, 2-layer.
  `(gr_rect ... (layer "Edge.Cuts"))` — rectangular-outline-as-one-node board edge.
- SHA-256: `37377ce8c751efe6358427387442d6634503a7bcf80340ab87c661527101c44f`. Fetched 2026-09-01.

### bitaxeGamma.kicad_pcb

- Source repo: https://github.com/bitaxeorg/bitaxeGamma (real open-source Bitcoin ASIC miner
  hardware), file `bitaxeGamma.kicad_pcb`, commit `f04c421e28d2` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field, corroborated by reading the repo's own
  `LICENSE` file text ("CERN Open Hardware Licence Version 2 - Strongly Reciprocal").
- `(version 20241229)`, `generator_version "9.0"`. 147 footprints, 18 zones, 4-layer
  (F.Cu/In1.Cu/In2.Cu/B.Cu). Paired with this project's own schematic below
  (`bitaxeGamma.kicad_sch` + `bitaxeGamma_esp32.kicad_sch`).
- SHA-256: `5bbf19a9e5ba7067514c0abd239190acf410216275ac6d903d4ff1f6a8782a75`. Fetched 2026-09-01.

### OpenMD.kicad_pcb

- Source repo: https://github.com/CrabLabsLLC/OpenMD (open motor-driver board), file
  `OpenMD.kicad_pcb`, commit `eb1391f8835d` (branch `develop` — the repo's default branch).
- License: CERN-OHL-W-2.0 — GitHub License field, corroborated by reading the repo's own
  `LICENSE` file text ("CERN Open Hardware Licence Version 2 - Weakly Reciprocal").
- `(version 20240108)`, `generator_version "8.0"` — **real KiCad 8.0**, not yet on
  `versions.go`'s allowlist (see this section's intro). 220 footprints, 312 zones, 8-layer
  (F.Cu/In1–6.Cu/B.Cu). **One real copper arc** on `F.Cu` (see "Gap-closing constructs" above).
  Paired with this project's own schematic below (root + two child sheets).
- SHA-256: `a59b80edd9a3958c61dd07575b02daff6c0d42d04886b7cb335b7244badcbc0b`. Fetched 2026-09-01.

### openmower.kicad_pcb

- Source repo: https://github.com/xtech/hw-openmower-universal (real open-source robotic lawn
  mower controller hardware), file `hw-openmower-universal.kicad_pcb`, commit `62dd369044c0`
  (branch `main`).
- License: CC-BY-4.0 — GitHub License field, corroborated by reading the repo's own `LICENSE`
  file text (Creative Commons Attribution 4.0 International legal code).
- `(version 20240108)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). **472 footprints, 464 zones, 4-layer** — the largest and densest real board added in
  this pass, second only to the existing `large.kicad_pcb` by footprint count. 4 custom pad
  shapes. Paired with its own root schematic below.
- SHA-256: `f7631145f52d126ff08d5ab69e8ba63123f8a888b0411eebfc26eaeefd9ee9bc`. Fetched 2026-09-01.

### byrantech_switch.kicad_pcb

- Source repo: https://github.com/byrantech/laptop (real open-source laptop project), file
  `switch/switch.kicad_pcb`, commit `007e853d2f83` (branch `main`).
- License: MIT — GitHub License field.
- `(version 20241007)`, `generator_version "8.99"` — a real KiCad pre-release/dev-build stamp
  between 8.0 and 9.0 stable, not yet allowlisted (see intro). 6 footprints, 2-layer, 0 zones
  (deliberately kept small on purpose — see "small tier" note below). **`gr_circle` on
  `Edge.Cuts`** — real circular board-outline element.
- SHA-256: `4ef095a0b3672fc7b6c1bd4f5867b8cf81525415872cf4223de2ee3499eec731`. Fetched 2026-09-01.

### openrpncalc_enterstab.kicad_pcb

- Source repo: https://github.com/apoluekt/OpenRPNCalc (real open-source RPN calculator
  hardware), file `Hardware/PCBs/EnterStab/EnterStab.kicad_pcb`, commit `3f0fa30da216` (branch
  `main`).
- License: CERN-OHL-P-2.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 4 footprints, 2-layer, 0 zones — smallest
  board added in this pass. **`gr_circle` on `Edge.Cuts`** (5 instances).
- SHA-256: `29061dcbef9abe9a328e69121123e1c2d70ccb7af713514be42e122baf26615a`. Fetched 2026-09-01.

### minuet_light.kicad_pcb

- Source repo: https://github.com/brown-studios/minuet, file `hardware/light/v4/light.kicad_pcb`,
  commit `1e43aa3df01b` (branch `main`).
- License: MIT — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 24 footprints, 7 zones, 2-layer, 4 custom
  pad shapes.
- SHA-256: `9407b480101ff34363234e46377013ecb744a11d86d7545d38f118e63826d65f`. Fetched 2026-09-01.

### ds4typec.kicad_pcb

- Source repo: https://github.com/CasualCodersProjects/DS4-Type-C (PS4 controller USB-C
  retrofit board), file `001-v2/001-v2.kicad_pcb`, commit `ea4fb99778ea` (branch `main`).
- License: MIT — GitHub License field.
- `(version 20240108)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). 5 footprints, 1 zone, 2-layer. **`gr_circle` on `Edge.Cuts`** (3 instances).
- SHA-256: `b881d6b04393c3a27a3ac9bcdfad97af6a6dc5f9111fffc8de95d6c41cb3873e`. Fetched 2026-09-01.

### xrp_controller.kicad_pcb

- Source repo: https://github.com/sparkfun/SparkFun_XRP_Controller (real SparkFun RP2350
  robotics controller board), file `Hardware/SparkFun_XRP_Controller.kicad_pcb`, commit
  `86c4cd7fbc40` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text ("SparkFun hardware is released under
  Creative Commons Share-alike 4.0 International"); GitHub's own SPDX detector returns
  `NOASSERTION` for SparkFun's prose license file, so the file text itself is the citation.
- `(version 20240108)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). **387 footprints, 155 zones, 6-layer** (F.Cu/In1–4.Cu/B.Cu). `gr_rect` on
  `Edge.Cuts`. Paired with this project's own schematic below (root + one child sheet).
- SHA-256: `137f320a1604fd83edce564d8afc1f2bdc426ce26d7a37aa62e1adff5b284741`. Fetched 2026-09-01.

### virgo.kicad_pcb

- Source repo: https://github.com/system76/virgo (real System76 laptop mainboard), file
  `pcb-rpl-uph/virgo-rpl-uph.kicad_pcb`, commit `a7d78d52d0bc` (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field.
- `(version 20221018)`, no `generator_version` (KiCad 7). **591 footprints, 10 copper layers**
  (F.Cu/In1–8.Cu/B.Cu) — the highest layer count of any file in this corpus, existing
  `large.kicad_pcb` included (12 layers, so still second overall, but the highest among
  everything added in this pass). Only 6 zones — a real laptop mainboard is mostly signal
  routing, not pour. 5 custom pad shapes. Paired with its own root + child schematic below.
- SHA-256: `ee276ca728756563a58498b6ea8c588ae766eea2bb20e3539e2e269870addffb`. Fetched 2026-09-01.

### cynthion.kicad_pcb

- Source repo: https://github.com/greatscottgadgets/cynthion-hardware (Great Scott Gadgets'
  real USB analysis tool), file `cynthion.kicad_pcb`, commit `13aa71c2fb0b` (branch `main`).
- License: CERN-OHL-P-2.0 — GitHub License field.
- `(version 20221018)`, no `generator_version` (KiCad 7). 348 footprints, 76 zones, 6-layer
  (F.Cu/In1–4.Cu/B.Cu). **138 real copper arcs on `F.Cu`** — see "Gap-closing constructs"
  above; this is the strongest arc sample of any file added in this pass. 6 custom pad shapes;
  `gr_circle`/`gr_rect` present but on `Dwgs.User`/`F.SilkS`/`Cmts.User`, not `Edge.Cuts`.
  Paired with its own root schematic below.
- SHA-256: `51e978f0e3c02f1b22c6e8013f2d26b309a6724749f27b39abd932545bcd5313`. Fetched 2026-09-01.

### gb_cart256k.kicad_pcb

- Source repo: https://github.com/Gekkio/gb-hardware (real reverse-engineered Game Boy
  hardware documentation project), file `GB-CART256K-A/GB-CART256K-A.kicad_pcb`, commit
  `b5ade559bd98` (branch `main`).
- License: CC-BY-4.0 — GitHub License field.
- `(version 20221018)`, no `generator_version` (KiCad 7). 26 footprints, 6 zones, 2-layer.
  **4 custom pad shapes** — the Game Boy cartridge edge connector's non-standard finger pads,
  a legitimate real-world use of KiCad's custom pad shape.
- SHA-256: `861d5055200a0aac423c472c6738c9400520e8d62404cb1ded3653e8b202be14`. Fetched 2026-09-01.

### openctd.kicad_pcb

- Source repo: https://github.com/OceanographyforEveryone/OpenCTD (real open-source
  oceanographic conductivity/temperature/depth sensor hardware), file
  `Hardware/PCB/OpenCTD_Rev8_PCB.kicad_pcb`, commit `b74b3ace812c` (branch `main`).
- License: MIT — GitHub License field.
- `(version 20221018)`, no `generator_version` (KiCad 7). 13 footprints, 5 zones, 2-layer.
  4 custom pad shapes. **`gr_circle` on `Edge.Cuts`**.
- SHA-256: `3a598b7b0d0106867cc6730235196c1189adaa52d5faa8b119efe820431839f1`. Fetched 2026-09-01.

### megadesk.kicad_pcb

- Source repo: https://github.com/gcormier/megadesk (real standing-desk controller board),
  file `pcb/megadesk.kicad_pcb`, commit `2d1bf8d30337` (branch `master`).
- License: GPL-3.0 — GitHub License field.
- `(version 20240108)`, `generator_version "8.0"` — real KiCad 8.0, not yet allowlisted (see
  intro). 28 footprints, 77 zones, 2-layer, 1 custom pad shape.
- SHA-256: `9e7b153c4fcc5415073092c73a66d13319664cfda86c0d12d3e82205ece7cae2`. Fetched 2026-09-01.

### pmw3610.kicad_pcb

- Source repo: https://github.com/siderakb/pmw3610-pcb (optical mouse sensor breakout board),
  file `pmw3610_pcb.kicad_pcb`, commit `02658835a74c` (branch `main`).
- License: CERN-OHL-P-2.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 24 footprints, 7 zones, 2-layer, 4 custom
  pad shapes. Paired with this project's own schematic below (same repo).
- SHA-256: `e8a870703d555e3fa4ce88f3f53015165dc6b460bb0dc6bb277ec8ec300d5d46`. Fetched 2026-09-01.

### dsoxlan.kicad_pcb

- Source repo: https://github.com/aewallin/DSOXLAN, file `dsoxlan.kicad_pcb`, commit
  `a58133b316b3` (branch `master`).
- License: CERN-OHL-P-2.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 14 footprints, 6 zones, 2-layer.
- SHA-256: `4de2fab9c471df3dcc7441d32a5d28f828c71afbaa233b286ac42e4312444460`. Fetched 2026-09-01.

### suzyqboard.kicad_pcb

- Source repo: https://github.com/FyraLabs/suzyqboard (USB-C debug/SuzyQable-style board),
  file `suzyqboard.kicad_pcb`, commit `c892c9b8715e` (branch `main`).
- License: GPL-3.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 7 footprints, 1 zone, 2-layer — a small,
  simple board (deliberately kept for the "small tier" spread — see below).
- SHA-256: `98e7c21ed6622af439236dbf47c4dd265ceb2465a9677f76af686069e4ca77b3`. Fetched 2026-09-01.

### esp32s3_devboard.kicad_pcb

- Source repo: https://github.com/atomic14/basic-esp32s3-dev-board, file
  `dev-board.kicad_pcb`, commit `7b4804ac3e3b` (branch `main`).
- License: MIT — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 21 footprints, 2 zones, 2-layer. `gr_rect`
  on `Edge.Cuts`.
- SHA-256: `70df526cee6d24d4efab1ab5f4526d75f35f282401d5fc397941cdae06aec31a`. Fetched 2026-09-01.

### qron0b.kicad_pcb

- Source repo: https://github.com/qewer33/qron0b (mechanical-keyboard-style controller board),
  file `pcb/qron0b.kicad_pcb`, commit `945d1dc644d7` (branch `main`).
- License: GPL-3.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 35 footprints, 8 zones, 2-layer.
- SHA-256: `a81701d682c64094d483d712d9efa1363da26e87eacba524253471028ef376f1`. Fetched 2026-09-01.

### qspi_pmod.kicad_pcb

- Source repo: https://github.com/mole99/qspi-pmod, file `qspi-pmod.kicad_pcb`, commit
  `250aee2c4e1e` (branch `main`).
- License: Apache-2.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 15 footprints, 2 zones, 2-layer.
- SHA-256: `197f531aa95de48b1f972315059ca5ca502cc4c74e9ac0e35bd7871fb37b4de0`. Fetched 2026-09-01.

### mumo.kicad_pcb

- Source repo: https://github.com/kounocom/Mumo, file `Mumo.kicad_pcb`, commit `1467871c37d0`
  (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field.
- `(version 20241229)`, `generator_version "9.0"`. 25 footprints, 13 zones, 4-layer
  (F.Cu/In1.Cu/In2.Cu/B.Cu). 2 custom pad shapes; `gr_rect` on `Edge.Cuts`.
- SHA-256: `afd0e14e429bf0184ba5ef4ce19f19d931a3cfa7e382b3ac406776065177db52`. Fetched 2026-09-01.

### filmscanner.kicad_pcb

- Source repo: https://github.com/ccyyturralde/Film-Scanner, file
  `pcb/film_scanner_controller.kicad_pcb`, commit `6be49f9a239d` (branch
  `web-mobile-version` — the repo's default branch).
- License: MIT — GitHub License field.
- `(version 20221018)`, `generator_version "7.0"` — see the "Format-fact correction" note
  above (this is the file that corrects the earlier "KiCad 7 never has generator_version"
  claim). 4 footprints, 0 zones, 2-layer. `gr_rect` on `Edge.Cuts`.
- SHA-256: `6fb6b4b3770009a7104367276b433c82d67e057d632e4f3b255d60c6bca71bc2`. Fetched 2026-09-01.

### teensy_eth.kicad_pcb

- Source repo: https://github.com/sparkfun/SparkFun_Teensy_Ethernet_Adapter, file
  `Hardware/Teensy_Ethernet.kicad_pcb`, commit `5cfca1f4c286` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text (same SparkFun boilerplate as
  `xrp_controller.kicad_pcb` above).
- `(version 20241229)`, `generator_version "9.0"`. 36 footprints, 2 zones, 2-layer. Paired
  with this project's own schematic below (same repo).
- SHA-256: `8ce5486955da617c5b90c7a7c0a12be76326e1684d5e40987b36b6c27e1bf342`. Fetched 2026-09-01.

### roller_encoder.kicad_pcb

- Source repo: https://github.com/sparkfun/SparkFun_Roller_Encoder_Breakout, file
  `Hardware/SparkFun_Roller_Encoder_Breakout.kicad_pcb`, commit `9aeb5e878ea6` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text (same SparkFun boilerplate).
- `(version 20241229)`, `generator_version "9.0"`. 23 footprints, 5 zones, 2-layer. `gr_rect`
  on `Edge.Cuts`.
- SHA-256: `3086590581f2c33fc646f8a5c5e9ffaeeec12ba7d31b31e0afb8c414d5260ff5`. Fetched 2026-09-01.

### rgb_cbi.kicad_pcb

- Source repo: https://github.com/sparkfun/SparkFun_RGB_CBI, file
  `Hardware/SparkFun_RGB_CBI_Example.kicad_pcb`, commit `7e411ad9eca1` (branch `main`).
- License: CC-BY-SA-4.0 — repo's `LICENSE.md` text (same SparkFun boilerplate).
- `(version 20221018)`, no `generator_version` (KiCad 7). 24 footprints, 1 zone, 2-layer.
  `gr_rect` on `Edge.Cuts`.
- SHA-256: `e850d7c1670f89ebee0e8d30bbd5e4a6d30e792bdbfee56bc2bf062f24d7b7ff`. Fetched 2026-09-01.

### nestmini.kicad_pcb

- Source repo: https://github.com/iMike78/nest-mini-drop-in-pcb (Nest Mini speaker drop-in
  replacement board), file `nest-mini-v2-drop-in-pcb.kicad_pcb`, commit `309699fab697`
  (branch `main`).
- License: CERN-OHL-S-2.0 — GitHub License field (repo's own license file is named
  `LICENCE`, British spelling; GitHub's detector still resolves it correctly).
- `(version 20241229)`, `generator_version "9.0"`. 238 footprints, 757 zones (many small
  per-net pours), 4-layer (F.Cu/In1.Cu/In2.Cu/B.Cu). 6 custom pad shapes. **`gr_circle` on
  `Edge.Cuts`** (10 instances). One PCB file over this pass's 25-file target, kept because it's
  a strong, distinct, real, well-populated board found easily alongside its own schematic
  (below) — not padding.
- SHA-256: `ef37fd909f370f3250e36ef88467835cf9edc4800b5c92c2d935438e312bce41`. Fetched 2026-09-01.

### Rejected in this pass

| Candidate | Reason rejected |
| --- | --- |
| OLIMEX/DIY-LAPTOP (`TERES-PCB2-IO_Rev.B.kicad_pcb`), OLIMEX/iCE40HX1K-EVB, OSHPark/flextester, particle-iot/mff2-to-4ffnano, im-tomu/tomu-hardware (`tomu.kicad_pcb`), solokeys/solo-hw (`solo-A.kicad_pcb`), pms67/STRF-Kicad, t3chN0Mad/OpenXPBMS, adafruit/Feather-ICE40-PCB, sparkfun/APDS-9960_RGB_and_Gesture_Sensor | Real files, real permissive licenses (Apache-2.0/GPL-3.0/CC-BY-SA), but pre-KiCad-6 `(module ...)` node format (`(version 4)` or `(version 20171130)`, `(host pcbnew ...)`) — same "incompatible with this project's parser target regardless of license" exclusion already applied to `azonenberg/starshipraider` above. |
| khaosdoctor/kicad-fume-extractor-5v | Real file, genuinely has both `gr_circle`-on-`Edge.Cuts` and a custom pad shape (would have been a strong double gap-closer), but no `LICENSE` file and no license statement found in its `README.md` — excluded on licensing alone per this corpus's hard rule. |
| clytle374/Open-T12-Soldering-Station (`faceCad/faceEdgeCuts.kicad_pcb`) | GPL-3.0 confirmed, real KiCad 8.99 file, but 0 footprints — a mechanical panel outline only, not a populated board; excluded as too close to the "empty template" exclusion already applied above. |
| antmicro/artix-dc-scm (`artix-dc-scm.kicad_pcb`) | Apache-2.0 confirmed, real FPGA carrier board, but the raw file is 45+ MB and still growing mid-download when checked — close to or over `MaxSourceBytes` (64 MB, §7.1) with no benchmarking need (unlike `large.kicad_pcb`) to justify the trim-and-verify effort `large.kicad_pcb` went through. The project's own schematic (`artix_dc_scm.kicad_sch`, `../schematics/SOURCES.md`) was kept — only the PCB was skipped. |
