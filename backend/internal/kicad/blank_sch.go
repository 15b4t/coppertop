package kicad

import (
	"context"
	_ "embed"
	"fmt"
)

// blankSchematicTemplate is a minimal, valid, empty schematic -- the
// version/generator/uuid/paper/title_block/lib_symbols/sheet_instances
// skeleton every real .kicad_sch file carries, with zero symbols/wires/
// junctions/labels/text. Mechanically derived from a real schematic, not
// hand-typed -- see testdata/SOURCES.md for exactly how and from what,
// mirroring blank.go's own NewBlankBoard/blank_board.kicad_pcb discipline.
//
//go:embed testdata/blank_schematic.kicad_sch
var blankSchematicTemplate []byte

// NewBlankSchematic parses a fresh copy of the embedded blank-schematic
// skeleton, replacing its own root (uuid ...) with a freshly generated one
// -- unlike NewBlankBoard, a schematic's root uuid is its own real identity
// (schsession's rootSheetUUID(), used by every placed symbol's own
// (instances ...) path), so every call must be independent, not a repeated
// parse of the identical template content.
func NewBlankSchematic(ctx context.Context) (*Document, error) {
	doc, err := ParseAs(ctx, string(blankSchematicTemplate), RootKiCadSch)
	if err != nil {
		return nil, fmt.Errorf("kicad: parsing embedded blank schematic template: %w", err)
	}
	uuidNode := doc.Root().Child("uuid")
	if uuidNode.IsNil() || uuidNode.NumChildren() < 2 {
		return nil, fmt.Errorf("kicad: embedded blank schematic template has no (uuid ...) node")
	}
	uuidNode.ChildAt(1).SetRaw(QuoteString(NewUUID()))
	return doc, nil
}
