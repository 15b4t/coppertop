// Package symbollib implements the platform-hosted schematic symbol
// library: docs/history/plan/phase_03.md §2.4's R-LIB-5 (hosted, versioned, pinned
// symbol libraries seeded from KiCad's own standard libraries), R-LIB-6
// (search by name/keyword/field), and R-LIB-9 (a missing-symbol lookup
// fails visibly, never silently substitutes). R-LIB-8 (per-project local
// symbol library) is a separate storage-layer feature for a later wiring
// step, mirrored from R-LIB-3's own footprint-side deferral one phase
// earlier; this package's data model doesn't preclude it -- every Symbol
// has a stable ID a project could reference from its own store.
//
// Seed data (backend/internal/symbollib/seed/) is a real, verbatim subset
// of the kicad-symbols Debian package's own .kicad_sym library files -- see
// seed/SOURCES.md for exactly which libraries, the pinned upstream
// version, and the re-seed procedure. It is embedded into the binary via
// an embed.FS, same rationale as internal/footprintlib's own seedFS.
//
// # Reading .kicad_sym files
//
// A .kicad_sym file is the same S-expression grammar internal/kicad's
// lexer/parser already implement -- confirmed directly against real files
// (root head "kicad_symbol_lib", identical (version ...)/(generator ...)
// shape to a schematic's own). Its per-symbol node shape
// ((symbol "Name" (property ...) (symbol "Name_U_S" ...) ...)) is
// structurally identical to one entry of a *schematic's* own embedded
// (lib_symbols ...) cache (see docs/architecture/schematic-editor.md's
// "Symbol library resolution"), so this package reuses
// internal/schview.ParseSymbolDef verbatim rather than a second
// implementation of the same graphics/pin extraction that could silently
// drift from the render-only viewer's own.
//
// # Derived symbols
//
// A real, common KiCad mechanism this package must handle (not a rare edge
// case -- 253/370 entries in the seeded Amplifier_Operational.kicad_sym and
// 140/311 in Transistor_BJT.kicad_sym use it): a symbol can carry
// (extends "Parent") and no graphics of its own, reusing Parent's body/pins
// wholesale. See symbol.go's Symbol.graphicsSource doc comment for how this
// package resolves that at load time, and instantiate.go's Instantiate for
// why a derived symbol's placed copy is flattened (ancestor graphics
// spliced in directly, (extends ...) dropped) rather than preserved --
// whether real KiCad's own embedded lib_symbols cache represents a derived
// symbol the same way its library file does is a real, unverified
// file-format fact (none of this project's own corpus schematics contain
// one to check against), so this package sidesteps needing that fact
// rather than guessing it.
package symbollib
