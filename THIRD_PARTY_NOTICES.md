# Third-party notices

## KiCad libraries (bundled)

`backend/internal/footprintlib/seed/` and `backend/internal/symbollib/seed/` contain a verbatim subset of
KiCad's official footprint and symbol libraries (version 7.0.11, as packaged by Debian). They are embedded in
the server binary to provide the hosted symbol and footprint libraries.

These files are copyright the KiCad Library Team and contributors and are licensed under
[CC-BY-SA 4.0 with the KiCad libraries exception](https://www.kicad.org/libraries/license/), which lets you use
the libraries in your own designs without applying the license to those designs. The files themselves keep
that license, separate from this repository's MIT license. See each `seed/SOURCES.md` for the exact package
and the list of libraries included.

## KiCad (not bundled)

`kicad-cli` runs as a separate process inside a Docker container (`kicad/kicad`) for DRC, ERC, export and
import. KiCad is licensed under GPL-3.0-or-later. Nothing from KiCad is linked into this project's binaries.

## Dependencies

Go and npm dependencies are listed in `backend/go.mod` and `frontend/package.json` and keep their own
licenses.

## Test boards

Real boards used by some tests are downloaded on request by `scripts/fetch-test-boards.sh` and are not part of
this repository. See `docs/test-boards.md`.
