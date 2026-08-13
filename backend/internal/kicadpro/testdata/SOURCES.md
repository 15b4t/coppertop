# Test fixture sources

These `.kicad_pro` files are copied verbatim from this machine's installed
KiCad 7.0.11 (`kicad-demos` and `kicad-templates` Debian packages), used only
as internal parser/round-trip test fixtures for `internal/kicadpro` -- never
shipped to end users or distributed as part of this product. Not subject to
OQ-7's redistribution question (that's about hosted footprint/symbol
libraries served to users as a product feature); this is standard practice
of using real vendor example files for local test verification.

- `electric.kicad_pro`: `/usr/share/kicad/demos/electric/electric.kicad_pro`
- `arduino_uno.kicad_pro`: `/usr/share/kicad/template/Arduino_Uno/Arduino_Uno.kicad_pro`
- `pspice.kicad_pro`: `/usr/share/kicad/demos/simulation/pspice/pspice.kicad_pro`

License: GPL-3+ (KiCad project, `Source: https://gitlab.com/kicad/code/kicad.git`,
per `/usr/share/doc/kicad-demos/copyright`).

## Verification method

Before writing any parser code, all 34 `.kicad_pro` files shipped by
`kicad-demos`+`kicad-templates` on this machine were round-tripped through
`encoding/json` configured with `Decoder.UseNumber()` (preserves exact
numeric literal text) and `Encoder.SetIndent("", "  ")` +
`SetEscapeHTML(false)`. All 34 matched their original bytes exactly,
including full key ordering at every nesting level -- confirming
empirically (not assumed) that KiCad's own writer always emits object keys
alphabetically sorted, which is exactly what `encoding/json` does for a
`map[string]interface{}`. This is why `internal/kicadpro` does not need a
hand-rolled lossless JSON tree mirroring `internal/kicad/node.go`'s
`Leading`/`Trailing` capture -- the standard library, configured correctly,
already achieves byte-exact round-trip on real files.
