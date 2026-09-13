package kicadpro

import (
	_ "embed"
	"fmt"
)

// blankProjectTemplate is KiCad's own literal "New Project" seed file
// (`/usr/share/kicad/template/kicad.kicad_pro`, owned by the `kicad` Debian
// package -- see testdata/SOURCES.md), embedded verbatim. Used as the
// starting point for a project that has no associated .kicad_pro yet (e.g.
// one created from a bare .kicad_pcb upload -- see
// docs/architecture/storage-and-revisions.md's multi-file project
// model). Its net_settings.classes is a real, verified [] -- not a
// fabricated "Default" class, since real corpus checking found no single
// safe stand-in value set (testdata/SOURCES.md).
//
//go:embed testdata/blank_project.kicad_pro
var blankProjectTemplate []byte

// NewBlankProject parses a fresh copy of the blank template and sets its
// meta.filename to name -- the one field that's genuinely per-project
// rather than shared starting state (real files always carry the project's
// own basename here, confirmed against every fixture in testdata).
func NewBlankProject(name string) (*Document, error) {
	doc, err := Parse(blankProjectTemplate)
	if err != nil {
		return nil, fmt.Errorf("kicadpro: parsing embedded blank template: %w", err)
	}
	root, ok := doc.Root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: blank template root is not an object")
	}
	meta, ok := root["meta"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("kicadpro: blank template has no meta object")
	}
	meta["filename"] = name
	return doc, nil
}
