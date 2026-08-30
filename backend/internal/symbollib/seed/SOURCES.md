# Symbol seed sources (R-LIB-5 pinning record)

This directory is a real, verbatim subset of KiCad's own standard schematic
symbol libraries, checked into the repo so the platform's hosted symbol
library is deterministic and reproducible without depending on the build/test
machine having `kicad-symbols` installed -- same discipline as
`internal/footprintlib/seed/SOURCES.md` (R-LIB-1), one phase earlier.

## Pinned upstream version

- **Debian package:** `kicad-symbols`
- **Version:** `7.0.11-1` (architecture `all`) -- the same KiCad release
  footprintlib's own seed was pinned to, verified via `dpkg -l kicad-symbols`
  on the dev sandbox, 2026-08-30.
- **Upstream location this was copied from:** `/usr/share/kicad/symbols/*.kicad_sym`
  (installed by the Debian package above; these are KiCad's own official
  `kicad-symbols` library files, not third-party or generated content).

Every `.kicad_sym` file below is byte-for-byte what the Debian package
installed -- nothing was reformatted, regenerated, or hand-edited. Unlike
`.kicad_mod` (one footprint per file), a `.kicad_sym` file is itself a whole
library holding many `(symbol "Name" ...)` top-level definitions, so this
directory embeds whole real library files rather than hand-picked individual
symbols within them -- the same file-level granularity footprintlib's own
seed uses for `.pretty` directories, applied at this format's natural unit.

## Libraries included and why

| Library (`.kicad_sym` file)       | Why |
| ---------------------------------- | --- |
| `Device.kicad_sym`                 | Passives and generic actives: resistor, capacitor (multiple styles), inductor, crystal, fuse, switch, relay, thermistor, potentiometer, generic diode/LED/transistor placeholders. The single highest-value file for a usable schematic. |
| `power.kicad_sym`                  | Power-flag symbols (GND, +5V, +3V3, +12V, VCC, ...) -- every real schematic needs at least a ground symbol; these are the implicit-net mechanism R-SCH-2 requires. |
| `Connector_Generic.kicad_sym`      | Generic N-pin connectors (`Conn_01xNN`/`Conn_02xNN`), needed for any board's off-board wiring. |
| `Amplifier_Operational.kicad_sym`  | Op-amps (e.g. LM358-family parts) -- this project's own schematic corpus (`backend/testdata/schematics/ampli_ht.kicad_sch`) already exercises real op-amp circuits, so the hosted library should be able to build an equivalent circuit from scratch. |
| `Transistor_BJT.kicad_sym`         | Discrete bipolar transistors, a common building block not covered by Device's generic placeholder. |

**Total: 5 real symbol library files, ~8.7 MB, several thousand real symbol
definitions** (exact count is whatever `go test ./internal/symbollib/...`
reports it loaded -- not hand-counted here, since that count is exactly what
this package's own tests already assert against real data).

## Re-seeding from a newer KiCad release (deliberate, versioned action)

Same procedure as `internal/footprintlib/seed/SOURCES.md`'s own re-seed
section: install/locate the new `kicad-symbols` package, replace the files
under this directory with the new package's copies of the same library
names (or add new ones), update the version string here and in
`backend/internal/symbollib/seed.go`'s `SourceVersion` constant, re-run
`go test ./internal/symbollib/...`, and commit the diff as its own commit.
