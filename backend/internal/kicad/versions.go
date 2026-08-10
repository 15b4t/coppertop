package kicad

// SupportedVersions is the explicit allowlist of (version ...) integers this
// backend accepts for write access. It is intentionally empty: per OQ-2
// (docs/architecture_phase_01.md §11), exact version integers per KiCad
// major release must be confirmed against real exported files, not recalled
// from memory. Populate this only after verifying against testdata/boards.
var SupportedVersions = map[string]bool{}

// IsSupportedVersion reports whether the given (version ...) value from a
// .kicad_pcb file is on the allowlist. An unsupported version must load
// read-only (§7.2) — it must never block ingest outright, since read-only
// viewing of an unrecognized version is still valuable and safe.
func IsSupportedVersion(version string) bool {
	return SupportedVersions[version]
}
