# Footprint seed sources (R-LIB-1 pinning record)

This directory is a real, verbatim subset of KiCad's own standard footprint
libraries, checked into the repo so the platform's hosted footprint library
is deterministic and reproducible without depending on the build/test
machine having `kicad-footprints` installed.

## Pinned upstream version

- **Debian package:** `kicad-footprints`
- **Version:** `7.0.11-1` (architecture `all`)
- **Checked via:** `dpkg -l kicad-footprints` on the dev sandbox, 2026-08-13.
- **Upstream location this was copied from:** `/usr/share/kicad/footprints/*.pretty`
  (installed by the Debian package above; these are KiCad's own official
  `kicad-footprints` library files, not third-party or generated content).

Every `.kicad_mod` file below is byte-for-byte what the Debian package
installed — nothing was reformatted, regenerated, or hand-edited.

## Libraries included and why

A representative, real cross-section rather than the whole ~13,700-file
upstream set:

| Library (`.pretty` dir)             | Footprints | Why |
| ------------------------------------ | ---------- | --- |
| `Resistor_SMD.pretty`                 | 63         | Named explicitly in the task brief; common, small, good `0805`-style search test case. |
| `Capacitor_SMD.pretty`                 | 101        | Named explicitly; pairs with resistors for realistic BOM coverage. |
| `Package_SO.pretty`                    | 349        | Named explicitly; IC packages (SOIC/SO), tests larger, more complex geometry (many pads, silkscreen, courtyard, fab layers). |
| `Connector_PinHeader_2.54mm.pretty`    | 278        | Named explicitly; connectors, tests high pad-count footprints and a different naming/tag convention. |
| `Diode_SMD.pretty`                     | 82         | Adds another common discrete category for search-query diversity. |
| `LED_SMD.pretty`                       | 87         | Same — search-query diversity (`"led"`, `"0805"` overlaps with resistors). |

**Total: 960 real footprints across 6 libraries, ~11 MB.**

## Re-seeding from a newer KiCad release (deliberate, versioned action)

R-LIB-1 requires this to never drift silently. To re-seed from a newer
`kicad-footprints` release:

1. Install/locate the new package version and confirm it with
   `dpkg -l kicad-footprints` (or the equivalent on the build machine).
2. Replace the `.pretty` directories under this `seed/` directory with the
   new package's copies of the *same* library names (or add new ones).
3. Update the version string in this file and in
   `backend/internal/footprintlib/seed.go`'s `SourceVersion` constant.
4. Re-run `go test ./internal/footprintlib/...` — the loader and search
   tests assert against real footprint names/tags, so a renamed or removed
   upstream footprint will surface as a test failure, not a silent gap.
5. Commit the diff as its own commit so the re-seed is a visible, reviewable
   event, not folded into an unrelated change.

This process is manual by design for now (no automated fetch-and-copy
script) — the source files are only ever a local package install away, and
scripting a network fetch was judged out of scope for this package.
