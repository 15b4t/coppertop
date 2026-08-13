// Package footprintlib implements the platform-hosted footprint library:
// docs/plan/phase_02.md §5.4's R-LIB-1 (hosted, versioned, pinned footprint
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
// # Why this package has its own tiny S-expression parser (sexpr.go)
//
// A .kicad_mod file is the same S-expression grammar internal/kicad's
// lexer/parser already implement for .kicad_pcb -- verified directly
// against real files (e.g. seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod):
// same parenthesized-list structure, same bare/quoted atom rules, same
// backslash-escaping inside quoted atoms. But two things block calling
// internal/kicad.Parse directly: it hard-requires the top-level list's
// head to be "kicad_pcb" (a .kicad_mod file's root is "footprint", so this
// would fail for every file), and the lexer/parser types that actually
// implement the grammar are unexported, so they can't be driven from
// another package without modifying internal/kicad itself. This task's
// scope is explicitly "work only in your new package" to avoid conflicts
// with parallel edits elsewhere in internal/kicad -- so instead of
// modifying that package, this package carries its own small (~100 line)
// copy of the same grammar in sexpr.go, verified byte-exact against real
// seed files (see roundtrip_test.go), and builds the exact same
// kicad.Node/kicad.Kind values the rest of the system already uses, plus
// reuses internal/kicad's exported helpers directly wherever possible
// (kicad.Node.Child, kicad.AtomValue, kicad.NewUUID, kicad.Serialize,
// kicad.DetectIdentityStyle) so its output is a genuine, drop-in
// *kicad.Node subtree, not a parallel node representation.
package footprintlib
