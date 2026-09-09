# Benchmark corpus

Per `docs/plan/phase_01.md` §10.1, three real `.kicad_pcb` files belong here, pinned by
SHA-256, one per tier:

| Tier     | Target shape                                                             |
| -------- | ------------------------------------------------------------------------- |
| `small`  | 2-layer, ~50 footprints, no zones                                         |
| `medium` | 4-layer, ~400 footprints, filled zones, THT + SMD mix                     |
| `large`  | 4+ layer, ~2,000 footprints, dense zones, arcs, both sides populated      |

Selection criterion: permissively-licensed open-source hardware exported from a supported KiCad
release.

Status: fully populated. `small.kicad_pcb` (KiCad 9.0) and `medium.kicad_pcb` (KiCad 7) are sourced
and license-verified; `large.kicad_pcb` (KiCad 9.0, 1,508 footprints, 12 copper layers, real arcs,
both sides populated) is sourced from a board the project owner supplied directly, with its
license **not independently verified** (explicitly waived for this benchmarking-only file) and
trimmed of non-geometry BOM/PLM metadata to fit under the 64 MB parse limit — see `SOURCES.md` for
the full provenance, the exact trim applied, and why it's lossless for everything this codebase
uses. All three are pinned by SHA-256 in `SHA256SUMS`.

Note: the three files are from different KiCad majors (9, 7, and 9 respectively) — see SOURCES.md
for why the version constraint was relaxed for medium/large specifically.

## Beyond the 3-tier benchmark set

This directory also holds a much larger real-file corpus, unrelated to the 3-tier benchmark table
above, sourced for T-1 round-trip coverage and (per `docs/plan/phase_06.md` R-AI-1) Phase 6's AI
work: 72 real `.kicad_pcb` files as of the 2026-09-09 "Second corpus expansion pass" in SOURCES.md
(up from 34 after the 2026-09-01 "Track 0" pass, up from the original 4). Every file here is real,
license-verified, and passes `TestT1ByteExactRoundTrip` — see SOURCES.md for full per-file
provenance. `SHA256SUMS` currently only pins the original 4-file benchmark set, not this larger
corpus; regenerating it for all files is tracked as follow-up, not done in this pass.
