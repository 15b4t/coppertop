# Benchmark corpus

Per `docs/architecture_phase_01.md` §10.1, three real `.kicad_pcb` files belong here, pinned by
SHA-256, one per tier:

| Tier     | Target shape                                                             |
| -------- | ------------------------------------------------------------------------- |
| `small`  | 2-layer, ~50 footprints, no zones                                         |
| `medium` | 4-layer, ~400 footprints, filled zones, THT + SMD mix                     |
| `large`  | 4+ layer, ~2,000 footprints, dense zones, arcs, both sides populated      |

Selection criterion: permissively-licensed open-source hardware exported from a supported KiCad
release.

Status: partially populated. `small.kicad_pcb` (KiCad 9.0) and `medium.kicad_pcb` (KiCad 7) are
sourced, license-verified, and pinned (see `SOURCES.md` and `SHA256SUMS`). `large` is **not yet
sourced** after two search passes (~30 GitHub queries, ~60 repos checked) — see `SOURCES.md` for
the full log, rejected candidates, and recommended next steps (the ~2,000-footprint target appears
to be rare-to-nonexistent among real, permissively-licensed, publicly-shared KiCad boards). Do not
fabricate a placeholder file for it; CLAUDE.md forbids guessing file-format facts into the system,
and T-1..T-3, §4.6, and OQ-2/OQ-4 all depend on real files.

Note: small.kicad_pcb and medium.kicad_pcb are from different KiCad majors (9 and 7 respectively)
— see SOURCES.md for why the version constraint was relaxed for medium/large specifically.
