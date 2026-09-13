package footprintlib

import (
	"context"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// parseFootprintSource parses one .kicad_mod file's content into a lossless
// *kicad.Document.
//
// A .kicad_mod file is the same S-expression grammar internal/kicad already
// implements for .kicad_pcb -- verified directly against real files (e.g.
// seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod): same parenthesized-
// list structure, same bare/quoted atom rules, same backslash-escaping
// inside quoted atoms. Only the root list's head differs, which is exactly
// what kicad.ParseAsFootprint pins for this format (kicad.Parse's own
// wantRoot parameter, generalized).
//
// context.Background() is used deliberately rather than plumbing a caller's
// context through: the only inputs are the go:embed'd seed files, which are
// fixed, trusted, and parsed once at library-load time. The ingest guards
// (see docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening": size, depth, token cap) still apply.
func parseFootprintSource(src string) (*kicad.Document, error) {
	doc, err := kicad.ParseAsFootprint(context.Background(), src)
	if err != nil {
		return nil, fmt.Errorf("footprintlib: %w", err)
	}
	return doc, nil
}
