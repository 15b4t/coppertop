# Cross-platform import corpus sources

## AVR-ZIF-programming-socket.json

Added 2026-09-01 for cross-platform import (MVP v2 Pillar 2,
`tmp/planning/MVP_ROADMAP_V2.md` §4.1) — the real EasyEDA PCB source file
used to verify `internal/convert`'s pcbnew `PCB_IO_MGR.Load(EASYEDA, ...)`
path against real foreign-format content, not a synthetic fixture.

- **Source**: [`julianschuler/AVR-ZIF-programming-socket`](https://github.com/julianschuler/AVR-ZIF-programming-socket),
  `EasyEDA-PCB.json` at commit on the `master` branch, fetched 2026-09-01
  via `raw.githubusercontent.com`.
- **License**: MIT (`LICENSE.txt` in that repo, Copyright (c) 2019 Julian
  Schuler) — redistribution as a test fixture is permitted; this file keeps
  the original name (`EasyEDA-PCB.json` → renamed here to match the
  repo-name convention this project's other `SOURCES.md` files use).
- **Real EasyEDA "Source File" JSON** (`docs.easyeda.com`'s own name for
  this export shape — File → Export → EasyEDA... in the EasyEDA Standard
  editor), not hand-written or reverse-engineered from documentation.
- **Verified real content, not just a valid-looking file**: parsed by a
  real KiCad 9.0.9 `pcbnew` (`kicad/kicad:9.0` Docker image)
  `PCB_IO_MGR.Load(pcbnew.PCB_IO_MGR.EASYEDA, ...)` call, which is the same
  mechanism `internal/convert` invokes in production. Real, measured result
  of that load: 34 footprints, 375 items from `board.Tracks()` (pcbnew's
  own API counts vias together with straight segments) — split out via a
  raw grep of the converted `.kicad_pcb`'s own `(segment ...)`/`(via ...)`
  nodes: 358 segments + 17 vias = 375, confirming the two counts agree.
  The resulting `.kicad_pcb`
  (`generator_version "9.0"`, `(version 20241229)` — already in this
  project's `SupportedVersions` allowlist) round-trips byte-exact through
  this project's own `internal/kicad` parser/serializer (T-1), confirmed
  before this fixture was added, not assumed.
