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
//   - "20250114": KiCad 9.0 (generator "eeschema", generator_version "9.0").
//     Confirmed 2026-09-01 against a real user-supplied file
//     (tmp/corpus/schematics/USB-C.kicad_sch, 20 symbols/36 wires/23
//     no-connects -- NOT committed to this repo: gitignored, provenance/
//     license undetermined) three ways: this codebase's own parse ->
//     serialize round-trips byte-exact (T-1's own discipline, checked with
//     a throwaway cmd/rtcheck_scratch harness, not assumed); schview.Extract
//     resolves every one of its 20 symbols' lib_id against its own
//     lib_symbols with zero unresolved; and the file independently passes a
//     real `kicad-cli sch erc` run under the project's own kicad/kicad:9.0
//     Docker image (54 real violations reported, i.e. genuinely parsed and
//     analyzed, not silently skipped). Same shape family as the v10 entry
//     above (quoted strings, tab indentation, generator_version present) --
//     the KiCad 9 kicad-cli in this project's own Docker image has no `sch
//     upgrade` subcommand (only erc/export, confirmed via `kicad-cli sch
//     --help`), so unlike every other entry here this one could not be
//     mechanically re-derived from an already-committed source file; the
//     write-path claim (a session-mutated file built from this version is
//     still real-KiCad-9-acceptable) is verified by
//     internal/schsession/kicad9_write_verify_test.go, skipped when that
//     same uncommitted file isn't present locally.
//   - "20221206": KiCad 7 (generator "eeschema", no generator_version field).
//     Confirmed against backend/testdata/schematics/Arduino_Uno.kicad_sch
//     (kicad-templates 7.0.9-1).
//   - "20230121": KiCad 7 (generator "eeschema", no generator_version field).
//     Confirmed against backend/testdata/schematics/complex_hierarchy.kicad_sch
//     and ampli_ht.kicad_sch (kicad-demos 7.0.11+dfsg-1build4).
//   - "20231120": KiCad 8.0 (generator "eeschema", generator_version "8.0").
//     Added 2026-09-01 during Track 0 corpus expansion (docs/history/ROADMAP.md),
//     confirmed against 7 independent real, permissively-licensed corpus
//     schematics -- OpenMD.kicad_sch, OpenMD_Drivers.kicad_sch,
//     OpenMD_VSupply.kicad_sch, openmower.kicad_sch, roba_pmw3610.kicad_sch,
//     xrp_controller.kicad_sch, xrp_core.kicad_sch (see
//     backend/testdata/schematics/SOURCES.md). Notably **distinct from**
//     the PCB side's own "20240108" KiCad-8.0 entry (versions.go) despite
//     both being generator_version "8.0" -- real, direct confirmation of
//     this file's own standing warning that schematic and board version
//     numbering are tracked independently and must never be inferred from
//     each other. All 7 pass TestParseSourceRoundTrip unmodified
//     (byte-exact parse->serialize); no KiCad 8.x kicad-cli binary was run
//     against them (none was available in this environment), so this entry
//     leans on cross-corroborated real files plus this codebase's own
//     round-trip guarantee, the same evidentiary shape as the PCB side's
//     "20241229"/"20240108" entries.
//   - "20211123": KiCad 6.0, inferred rather than directly confirmed --
//     no generator_version field (that field postdates this release, same
//     absence pattern as the KiCad 7 entries above), but the file's own
//     (lib_symbols ...) cache and (symbol ...) placement structure are
//     already the modern post-KiCad-6 S-expression schematic format, not
//     the pre-6 plain-text EESchema format, so it parses and round-trips
//     cleanly under this codebase's unmodified parser. Confirmed against
//     one real, permissively-licensed file, m5stack_extport.kicad_sch (see
//     SOURCES.md) -- single-file evidence, disclosed as such, no second
//     independent KiCad-6 schematic was found during this pass. Passes
//     TestParseSourceRoundTrip unmodified. The oldest schematic-format
//     version this codebase accepts for write access as of this entry.
//
// See backend/testdata/schematics/SOURCES.md for full provenance.
var SupportedSchematicVersions = map[string]bool{
	"20260306": true,
	"20250114": true,
	"20221206": true,
	"20230121": true,
	"20231120": true,
	"20211123": true,
}

// IsSupportedSchematicVersion reports whether the given (version ...) value
// from a .kicad_sch file is on the allowlist. An unsupported version must
// load read-only, never block ingest outright -- same rule as
// IsSupportedVersion for .kicad_pcb.
func IsSupportedSchematicVersion(version string) bool {
	return SupportedSchematicVersions[version]
}
