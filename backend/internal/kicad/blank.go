package kicad

import (
	"context"
	_ "embed"
	"fmt"
)

// blankBoardTemplate is a minimal, valid, empty PCB -- the version/
// generator/general/paper/layers/setup/net-0 skeleton every real
// .kicad_pcb file carries, with zero footprints/traces/vias/zones/
// graphics. Mechanically derived from a real board, not copied verbatim
// (no real "blank .kicad_pcb" file exists anywhere to copy from -- see
// testdata/SOURCES.md for exactly how and from what).
//
//go:embed testdata/blank_board.kicad_pcb
var blankBoardTemplate []byte

// NewBlankBoard parses a fresh copy of the embedded blank-board skeleton --
// the starting point for a project created without an uploaded file
// (cmd/server's "blank project" endpoint). There is no per-project field to
// set afterward the way internal/kicadpro.NewBlankProject sets meta.filename:
// a .kicad_pcb carries no project name inside its own content, so every
// call returns an independent parse of the identical template.
func NewBlankBoard(ctx context.Context) (*Document, error) {
	doc, err := ParseAsPCB(ctx, string(blankBoardTemplate))
	if err != nil {
		return nil, fmt.Errorf("kicad: parsing embedded blank board template: %w", err)
	}
	return doc, nil
}
