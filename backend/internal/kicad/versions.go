package kicad

// LegacyExcludedVersions are (version ...) integers real corpus files use
// that are deliberately never added to SupportedVersions -- see that var's
// doc comment for why: (module ...) vs (footprint ...) node shape, not
// round-trip safety, is the blocker. Exported and documented here, not
// buried as a magic list inside a test, so TestCorpusVersionsAreAllowlisted
// can tell "a real gap, go fix it" apart from "a known, permanent exclusion"
// instead of failing on both identically forever.
//
//   - "4": KiCad 4, (module ...) format.
//   - "20160815", "20170123": KiCad 4/5-era, (module ...) format.
//   - "20171130": KiCad 5, (module ...) format.
//
// All four round-trip byte-exact (parse -> serialize is safe, confirmed via
// TestT1ByteExactRoundTrip against 19 real corpus files, e.g.
// boatcontrol.kicad_pcb, wnm_mk1.kicad_pcb -- see
// backend/testdata/boards/SOURCES.md), but internal/kicad/index.go's
// footprint index and internal/session's mutation code both key on
// Head() == "footprint" literally -- a (module ...) node is structurally
// invisible to them. Adding these versions to SupportedVersions would let
// such a file open as "writable" while MOVE_COMPONENT and every other
// footprint-mutating command silently finds zero footprints -- worse than
// today's read-only-with-warning fallback for an unsupported version. Do not
// add these without first teaching the index/session layer to recognize
// (module ...), which is real engineering work, not an allowlist edit.
var LegacyExcludedVersions = map[string]bool{
	"4":        true,
	"20160815": true,
	"20170123": true,
	"20171130": true,
}

// SupportedVersions is the explicit allowlist of (version ...) integers this
// backend accepts for write access. Per OQ-2 (docs/history/plan/phase_01.md
// §11), every entry here must be confirmed against a real exported file,
// never recalled from memory:
//
//   - "20260206": KiCad 10.0 (generator_version "10.0"). Confirmed
//     2026-08-31 via real, locally installed kicad-cli 10.0.6's own
//     `pcb upgrade`, run against backend/testdata/boards/small.kicad_pcb --
//     see backend/testdata/boards/small_v10.kicad_pcb and that directory's
//     SOURCES.md for the resulting fixture and full provenance.
//     Independently corroborated by a real third-party board
//     (FForzano/xgsail-e1, Apache-2.0) found during this project's own
//     large-tier corpus search, carrying the identical version integer
//     (see SOURCES.md's rejected-candidates table). KiCad 10 drops the
//     numeric net code entirely -- see internal/kicad/net.go's doc comment
//     for how this is handled without changing behavior for any
//     already-supported version.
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
//   - "20240108": KiCad 8.0 (generator_version "8.0"). Added 2026-09-01
//     during Track 0 corpus expansion (docs/history/ROADMAP.md), confirmed against
//     5 independent real, permissively-licensed corpus boards --
//     OpenMD.kicad_pcb, ds4typec.kicad_pcb, megadesk.kicad_pcb,
//     openmower.kicad_pcb, xrp_controller.kicad_pcb (see
//     backend/testdata/boards/SOURCES.md for full provenance/licenses) --
//     not a single-file guess. Every one of these 5 boards, plus the
//     "20241007" entry below, passes TestT1ByteExactRoundTrip unmodified
//     (byte-exact parse->serialize), which is the actual write-safety
//     evidence this allowlist entry rests on; no KiCad 8.x kicad-cli binary
//     was run against them (none was available in this environment), so
//     this entry -- like "20241229" above -- leans on cross-corroborated
//     real files plus this codebase's own round-trip guarantee rather than
//     a live reference-implementation check.
//   - "20241007": KiCad 8.99 (generator_version "8.99" -- a pre-9.0
//     development/RC build). Confirmed against byrantech_switch.kicad_pcb
//     (real, permissively-licensed corpus board, see SOURCES.md), passes
//     TestT1ByteExactRoundTrip. Single-file evidence, disclosed as such --
//     no second independent 8.99 board was found during this pass.
//   - "20211014": KiCad 6.0. Added 2026-09-09 during corpus-driven allowlist
//     extension, confirmed against 5 independent real, permissively-licensed
//     corpus boards -- eternal_keypad.kicad_pcb, misistemita_a06.kicad_pcb,
//     misistemita_a07.kicad_pcb, misistemita_c12.kicad_pcb,
//     openbook_c1.kicad_pcb (see backend/testdata/boards/SOURCES.md) --
//     every one uses the modern (footprint ...) node shape (verified by
//     direct grep, not assumed from the version number alone) and passes
//     TestT1ByteExactRoundTrip unmodified. Also corroborated live: the real
//     installed kicad-cli 7.0.11 opens and exports gerbers cleanly from two
//     of these files without error.
//
// Deliberately NOT added despite being present in the corpus: "4",
// "20160815", "20170123", "20171130" -- see LegacyExcludedVersions above for
// why (module ...) node shape, not round-trip safety, is the blocker.
//
// Do not add other version integers here without the same real-file
// verification.
var SupportedVersions = map[string]bool{
	"20260206": true,
	"20241229": true,
	"20221018": true,
	"20240108": true,
	"20241007": true,
	"20211014": true,
}

// IsSupportedVersion reports whether the given (version ...) value from a
// .kicad_pcb file is on the allowlist. An unsupported version must load
// read-only (docs/architecture/kicad-format-and-parsing.md's "Version
// support: a real, cited allowlist, not a guess") — it must never block
// ingest outright, since read-only viewing of an unrecognized version is
// still valuable and safe.
func IsSupportedVersion(version string) bool {
	return SupportedVersions[version]
}
