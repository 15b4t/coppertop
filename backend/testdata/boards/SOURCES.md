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
