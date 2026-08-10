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

This directory is intentionally empty. CLAUDE.md forbids guessing file-format facts into the
system, and the round-trip tests (T-1..T-3), performance gates (§4.6), and OQ-2/OQ-4 (§11) all
depend on real files, not placeholders. Before implementing the parser or its tests:

1. Source three real boards matching the shapes above.
2. Verify they open in the target KiCad release(s) this project supports.
3. Drop them in here and record their SHA-256 (e.g. a `SHA256SUMS` file) so the corpus is pinned.
4. Only then can OQ-1, OQ-2, and OQ-4 be answered from real evidence.
