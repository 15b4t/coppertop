package footprintlib

import "embed"

// seedFS embeds the real KiCad footprint files checked in under seed/ --
// see seed/SOURCES.md for exactly what's in there and where it came from.
// Embedding (rather than reading from disk at runtime) means the hosted
// library is reproducible from the binary alone and doesn't depend on the
// deployment host having kicad-footprints installed.
//
//go:embed seed
var seedFS embed.FS

// SourceVersion pins exactly which real KiCad footprint-library release
// this package's embedded seed data came from (R-LIB-1's "versioned and
// pinned" requirement) -- checked via `dpkg -l kicad-footprints` on the dev
// sandbox, 2026-08-13. See seed/SOURCES.md for the full provenance record
// and the re-seed procedure for a future KiCad release.
const SourceVersion = "kicad-footprints 7.0.11-1 (Debian package, all arch)"

// SeedLibraries lists the .pretty library directories embedded under
// seed/, matching seed/SOURCES.md's table. Informational -- Load walks the
// whole embedded tree regardless, this is just so a caller can display or
// assert on which libraries were seeded without re-deriving it from disk.
var SeedLibraries = []string{
	"Resistor_SMD",
	"Capacitor_SMD",
	"Package_SO",
	"Connector_PinHeader_2.54mm",
	"Diode_SMD",
	"LED_SMD",
}
