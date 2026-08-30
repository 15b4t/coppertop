package symbollib

import "embed"

// seedFS embeds the real KiCad symbol library files checked in under seed/
// -- see seed/SOURCES.md for exactly what's in there and where it came from.
// Embedding (rather than reading from disk at runtime) means the hosted
// library is reproducible from the binary alone and doesn't depend on the
// deployment host having kicad-symbols installed, same rationale as
// internal/footprintlib's own seedFS.
//
//go:embed seed
var seedFS embed.FS

// SourceVersion pins exactly which real KiCad symbol-library release this
// package's embedded seed data came from (R-LIB-5's "versioned and pinned"
// requirement) -- checked via `dpkg -l kicad-symbols` on the dev sandbox,
// 2026-08-30. See seed/SOURCES.md for the full provenance record and the
// re-seed procedure for a future KiCad release.
const SourceVersion = "kicad-symbols 7.0.11-1 (Debian package, all arch)"

// SeedLibraries lists the .kicad_sym files embedded under seed/, matching
// seed/SOURCES.md's table. Informational -- Load walks the whole embedded
// tree regardless, this is just so a caller can display or assert on which
// libraries were seeded without re-deriving it from disk.
var SeedLibraries = []string{
	"Device",
	"power",
	"Connector_Generic",
	"Amplifier_Operational",
	"Transistor_BJT",
}
