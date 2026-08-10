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
//   - "20221018": KiCad 7 (no generator_version field -- that field didn't
//     exist yet in KiCad 7's writer). Confirmed against
//     backend/testdata/boards/medium.kicad_pcb (real, MIT-licensed board).
//     Phase 1 targets KiCad 9.x; this entry is a deliberate, documented
//     widening because no real, populated, permissively-licensed KiCad-9
//     board near the medium tier's target complexity could be found (see
//     SOURCES.md) -- not a guess, a verified fact about a real file.
//
// Do not add other version integers here without the same real-file
// verification.
var SupportedVersions = map[string]bool{
	"20241229": true,
	"20221018": true,
}

// IsSupportedVersion reports whether the given (version ...) value from a
// .kicad_pcb file is on the allowlist. An unsupported version must load
// read-only (§7.2) — it must never block ingest outright, since read-only
// viewing of an unrecognized version is still valuable and safe.
func IsSupportedVersion(version string) bool {
	return SupportedVersions[version]
}
