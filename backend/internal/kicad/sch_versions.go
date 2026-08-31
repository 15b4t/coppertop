package kicad

// SupportedSchematicVersions is the explicit allowlist of a .kicad_sch
// file's (version ...) integer this backend accepts for write access,
// mirroring SupportedVersions' discipline for .kicad_pcb (versions.go):
// every entry here must be confirmed against a real exported file, never
// recalled from memory or guessed from KiCad's PCB-side version numbering.
//
//   - "20260306": KiCad 10.0 (generator "eeschema", generator_version
//     "10.0"). Confirmed 2026-08-31 via real, locally installed kicad-cli
//     10.0.6's own `sch upgrade`, run against
//     backend/testdata/schematics/Arduino_Uno.kicad_sch -- see
//     Arduino_Uno_v10.kicad_sch and this directory's SOURCES.md. Unlike the
//     PCB side, no schematic-side field changed shape in a way this
//     codebase reads/writes; only additive fields it doesn't touch
//     (body_style, do_not_autoplace, duplicate_pin_numbers_are_jumpers,
//     show_name, in_pos_files) -- this integer is distinct from and not
//     inferable from the PCB side's own "20260206" KiCad-10 entry
//     (versions.go), per this comment's own next paragraph.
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
	"20260306": true,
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
