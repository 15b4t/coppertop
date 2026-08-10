# Corpus sources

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

## medium.kicad_pcb — NOT SOURCED

## large.kicad_pcb — NOT SOURCED

Target shapes (§10.1): medium = 4-layer, ~400 footprints, filled zones,
THT+SMD mix; large = 4+ layer, ~2,000 footprints, dense zones, arcs, both
sides populated.

After an extensive GitHub code/repo search (multiple query strategies:
`generator_version "9.0"` content search across ~100 results, license-filtered
repo search, org-targeted search on known open-hardware publishers, and a
dedicated search for 4+ copper-layer boards via `In1.Cu`/`In2.Cu` content
matches), no candidate was found that is simultaneously:

1. Exported from KiCad 9.x (`(version 20241229)` / `generator_version "9.0"`,
   confirmed as the real KiCad 9.0 board-file version number across dozens of
   independent repos during this search — this is a solid data point for the
   version allowlist even though the medium/large files themselves are
   missing), and
2. Permissively licensed (MIT/Apache-2.0/BSD/CERN-OHL-P/S/CC-BY/CC0), and
3. Actually populated with real layout (many repos matching #1 turned out to
   be empty/template boards — just a `(kicad_pcb (version ...) (generator
   ...))` skeleton with zero footprints, committed by student/hobby projects
   that never got past project setup), and
4. Anywhere near the target complexity (4-layer, hundreds+ of footprints).

Every real, non-empty, KiCad-9.0, non-template board found in this search was
2-layer with well under 50 footprints. Larger real-world designs found via
search were disqualified for license (GPL-2.0/3.0, CC-BY-NC-SA — the NC
clause excludes it) or KiCad version (7/8, or a KiCad 10 dev file dated
2026-02-06 — see note below) rather than complexity.

Candidates evaluated and rejected for medium/large, for the record:

| Repo | Reason rejected |
| --- | --- |
| solosky/pixl.js | GPL-2.0; also KiCad ~6 (version 20211014) |
| VoronDesign/Voron-Tap | GPL-3.0; also KiCad 7 (version 20221018) |
| M17-Project/LinHT-hw, LinHT-rf-amp | CC-BY-NC-SA-4.0 (NonCommercial clause) |
| retsyx/amity | GPL-3.0 |
| FForzano/xgsail-e1 | Apache-2.0 (fine) but `generator_version "10.0"`, `(version 20260206)` — this is KiCad **10**, not 9.x. Worth flagging to the team: KiCad 10 apparently already exists as of the current date, so "latest stable" may no longer mean 9.x by the time this is read. |
| younsj97/OpenCockpit (8-layer board, would have been an excellent large-tier fit on complexity) | No license file; also KiCad 8 (`generator_version "8.0"`) |
| philibertc/micronova_controller_pcb | No license file |
| 0x62b/CM5_NAS, WolfNet-Computing/WolfNet-65C02-WBC, Andresse2020/NovaDrone-Hardware, tushroy/NodePilot, LSUTigerRacing/Electronics, liquid-rocketry-illinois/flight-computer-two-hw, dalton-herriman/i8088-KiCAD, phodina/openwrt-one, Rice-OwlSat/owlsat-hardware, jvanderberg/Breadboard-Buck-Converter, HalfSweet/HSE42, ManchesterStingerMotorsports/SDLH_EV, CarbonLattice/Updated-FOC, jwhitham/ventilation-system, Karpova-Lab/syringe-pump, TetsuroAndo/robo-racer, vejhawar0/drone | Board file is an empty/unpopulated KiCad 9.0 template (~14–78 bytes, no footprints) despite matching version/license search hits |

Recommendation: either (a) relax the KiCad-9-only constraint for medium/large
specifically so a real, complex, permissively-licensed board from KiCad 7/8
can be used (several exist, e.g. multi-hundred-footprint projects turn up
readily once the version filter is dropped), or (b) generate medium/large
synthetically via KiCad's own pcbnew scripting so the file is guaranteed
authentic KiCad output at a controlled shape — this was the alternative
approach in the original sourcing question. Sticking to "real GitHub project,
KiCad 9.0 only, permissive license, actually populated, 400+/2000+
footprints" simultaneously did not turn up a hit in this search.
