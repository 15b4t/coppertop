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

Status: partially populated. `small.kicad_pcb` is sourced, license-verified, and pinned (see
`SOURCES.md` and `SHA256SUMS`). `medium` and `large` are **not yet sourced** — see `SOURCES.md`
for the detailed search log and why, plus recommended next steps. Do not fabricate placeholder
files for these; CLAUDE.md forbids guessing file-format facts into the system, and T-1..T-3,
§4.6, and OQ-2/OQ-4 all depend on real files.
