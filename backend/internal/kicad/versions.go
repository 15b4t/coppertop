package kicad

// SupportedVersions is the explicit allowlist of (version ...) integers this
// backend accepts for write access. Per OQ-2 (docs/architecture_phase_01.md
// §11), every entry here must be confirmed against a real exported file,
// never recalled from memory:
//
//   - "20241229": KiCad 9.0 (generator_version "9.0"). Confirmed against
//     backend/testdata/boards/small.kicad_pcb (real, MIT-licensed board) and
//     cross-checked against dozens of independent open-source repositories
//     during corpus sourcing -- see backend/testdata/boards/SOURCES.md.
//
// This project targets KiCad 9.x for Phase 1; do not add other majors'
// version integers here without the same real-file verification.
var SupportedVersions = map[string]bool{
	"20241229": true,
}

// IsSupportedVersion reports whether the given (version ...) value from a
// .kicad_pcb file is on the allowlist. An unsupported version must load
// read-only (§7.2) — it must never block ingest outright, since read-only
// viewing of an unrecognized version is still valuable and safe.
func IsSupportedVersion(version string) bool {
	return SupportedVersions[version]
}
