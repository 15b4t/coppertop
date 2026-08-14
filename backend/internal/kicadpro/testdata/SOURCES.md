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
- `blank_project.kicad_pro`: `/usr/share/kicad/template/kicad.kicad_pro` (owned by the `kicad`
  Debian package per `dpkg -S`, not `kicad-templates` — this is the literal file KiCad's own "New
  Project" wizard seeds an empty project directory from: `net_settings.classes` is `[]`, no net
  class exists until pcbnew or this platform's own net-class editor adds one). This package embeds
  it (via `go:embed`, see `blank.go`) as the real, verified starting point for a project uploaded
  as a bare `.kicad_pcb` with no accompanying `.kicad_pro` — rather than fabricating plausible
  "Default" net-class numbers no source file actually attests to (real corpus check, `2026-08-14`:
  18 distinct real "Default" class value-sets found across the installed demos/templates, e.g.
  `track_width` ranging 0.2–0.635mm — confirming these are per-project user/tool state, not a fixed
  compiled-in constant safe to copy in as a stand-in).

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
