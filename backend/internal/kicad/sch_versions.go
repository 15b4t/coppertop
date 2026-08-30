package kicad

// SupportedSchematicVersions is the explicit allowlist of a .kicad_sch
// file's (version ...) integer this backend accepts for write access,
// mirroring SupportedVersions' discipline for .kicad_pcb (versions.go):
// every entry here must be confirmed against a real exported file, never
// recalled from memory or guessed from KiCad's PCB-side version numbering.
//
//   - "20221206": KiCad 7 (generator "eeschema", no generator_version field).
//     Confirmed against backend/testdata/schematics/Arduino_Uno.kicad_sch
//     (kicad-templates 7.0.9-1).
//   - "20230121": KiCad 7 (generator "eeschema", no generator_version field).
//     Confirmed against backend/testdata/schematics/complex_hierarchy.kicad_sch
//     and ampli_ht.kicad_sch (kicad-demos 7.0.11+dfsg-1build4).
//
// See backend/testdata/schematics/SOURCES.md for full provenance. No KiCad
// 8/9 .kicad_sch file has been found on this machine (checked, see
// SOURCES.md) -- do not add a version integer here on the assumption it
// matches the PCB-side KiCad 9 allowlist entry; schematic and board version
// numbering are tracked independently by KiCad and neither should be
// inferred from the other.
var SupportedSchematicVersions = map[string]bool{
	"20221206": true,
	"20230121": true,
}

// IsSupportedSchematicVersion reports whether the given (version ...) value
// from a .kicad_sch file is on the allowlist. An unsupported version must
// load read-only, never block ingest outright -- same rule as
// IsSupportedVersion for .kicad_pcb.
func IsSupportedSchematicVersion(version string) bool {
	return SupportedSchematicVersions[version]
}
