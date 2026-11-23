// Package footprintlib implements the platform-hosted footprint library:
// docs/history/plan/phase_02.md's R-LIB-1 (hosted, versioned, pinned footprint
// libraries seeded from KiCad's own standard libraries), R-LIB-2 (search by
// name/keyword/field), and R-LIB-4 (a missing-footprint lookup fails
// visibly, never silently substitutes). R-LIB-3 (per-project local
// footprint library) is a separate storage-layer feature for a later
// wiring step; this package's data model doesn't preclude it -- every
// Footprint has a stable ID a project could reference from its own store.
//
// Seed data (backend/internal/footprintlib/seed/) is a real, verbatim
// subset of the kicad-footprints Debian package's own .kicad_mod library
// files -- see seed/SOURCES.md for exactly which libraries, the pinned
// upstream version, and the re-seed procedure. It is embedded into the
// binary via go:embed so the hosted library is deterministic and doesn't
// depend on the runtime host having KiCad installed.
//
// # Reading .kicad_mod files
//
// A .kicad_mod file is the same S-expression grammar internal/kicad's
// lexer/parser already implement for .kicad_pcb -- verified directly
// against real files (e.g. seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod):
// same parenthesized-list structure, same bare/quoted atom rules, same
// backslash-escaping inside quoted atoms. Only the root list's head differs
// ("footprint" rather than "kicad_pcb"), so this package calls
// kicad.ParseAsFootprint directly (see parse.go) and builds genuine, drop-in
// kicad.Node subtrees.
//
// This package previously carried its own ~170-line copy of that grammar,
// because the parser's root-head check used to be hardcoded to the board
// format, with no parameter to point it at another one, and the lexer/
// parser types were unexported. Generalizing that check into what's now
// kicad.Parse's wantRoot parameter removed the need, deleting a second
// implementation of the highest-risk
// grammar in the repo -- two implementations of byte-exactness is one too
// many. The round-trip gate that verified the copy now verifies the shared
// implementation against the same real seed corpus (parse_test.go).
package footprintlib
