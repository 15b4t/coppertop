# Netlist fixture sources (Phase 3 slice 4)

`Arduino_Uno.net` is a real, unmodified `kicad-cli sch export netlist` output
(default `--format kicadsexpr`), generated against this project's own real
corpus file `backend/testdata/schematics/Arduino_Uno.kicad_sch`.

## How it was generated

```sh
docker run --rm -v <scratch>:/work -w /work kicad/kicad:9.0 \
  kicad-cli sch export netlist --output Arduino_Uno.net Arduino_Uno.kicad_sch
```

Run 2026-08-31 against the `kicad/kicad:9.0` Docker image (the same build
`internal/batch`'s own `OpERC`/`OpSchExportNetlist` use). Also independently
re-run against the locally installed `kicad-cli` (7.0.11) to confirm it opens
this KiCad-9-era schematic successfully too (see
`internal/batch/batch.go`'s `OpSchExportNetlist` doc comment for why that
was a real, unexpected finding worth recording) -- not currently registered
under the 7.0.11 build, but the fact was verified, not assumed.

28 real nets, 4 real components (`J1`-`J4`; the schematic's other 5 symbols
are power-flag symbols, which kicad-cli's own netlist export correctly
omits from `components` -- they contribute only to net membership).

## Re-generating after a KiCad upgrade

Same procedure as the schematic/footprint/symbol corpora's own re-seed
notes: re-run the command above against a newer `kicad/kicad:9.x` (or
successor) image, replace this file, update this note's date, and re-run
`go test ./internal/netlist/...` -- its own tests assert real counts from
this exact file, so a materially different kicad-cli output surfaces as a
test failure, not a silent drift.
