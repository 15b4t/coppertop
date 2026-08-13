package footprintlib

import (
	"fmt"
	"path"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Footprint is one hosted library footprint's searchable metadata plus its
// parsed geometry. ID is stable across the process lifetime (library:name,
// the same "Library:Name" convention real KiCad board files use for a
// placed footprint's lib_id -- verified against backend/testdata/boards/
// medium.kicad_pcb, e.g. (footprint "otter:R_0402" ...)) so a project's own
// local footprint reference (R-LIB-3, a later feature) has something
// stable to point at.
type Footprint struct {
	// ID is "Library:Name", e.g. "Resistor_SMD:R_0805_2012Metric".
	ID string
	// Library is the .pretty directory name with its suffix stripped,
	// e.g. "Resistor_SMD".
	Library string
	// Name is the footprint's own lib_id name as declared inside the
	// .kicad_mod file itself (the (footprint "NAME" ...) node's second
	// child), e.g. "R_0805_2012Metric".
	Name string
	// Description is the (descr "...") value, or "" if the file has none
	// (verified: not every real seed file has one).
	Description string
	// Tags is the (tags "...") value split on whitespace, or nil if the
	// file has none. Real files store this as one space-separated string,
	// e.g. (tags "Through hole pin header THT 1x02 2.54mm single row"),
	// not a list of quoted words -- verified against seed files.
	Tags []string
	// Attrs is every bare flag word in the footprint's (attr ...) node,
	// e.g. ["smd"], ["through_hole"], or nil if absent.
	Attrs []string
	// PadCount is the number of (pad ...) children, for search relevance
	// and sanity-checking; not a substitute for real geometry inspection.
	PadCount int
	// SourceFile is the embedded-FS-relative path this was parsed from,
	// kept for provenance/debugging (e.g. surfacing which real file a
	// search result came from).
	SourceFile string

	// root is the parsed (footprint ...) subtree exactly as read from the
	// library file. Never mutated in place -- Instantiate always returns a
	// deep clone -- so every Footprint in a Library is safe to share.
	root *kicad.Node
}

// parseFootprintFile parses one .kicad_mod file's content and extracts its
// searchable metadata. filePath is the embedded-FS path (e.g.
// "seed/Resistor_SMD.pretty/R_0805_2012Metric.kicad_mod"); its parent
// directory names the library (the .pretty suffix stripped), since a
// library file's own content never states which library it belongs to --
// verified: no library-name field exists inside the .kicad_mod grammar.
func parseFootprintFile(filePath, src string) (*Footprint, error) {
	root, _, err := parseSExpr(src)
	if err != nil {
		return nil, fmt.Errorf("footprintlib: %s: %w", filePath, err)
	}
	if root.Kind != kicad.KindList || root.Head() != "footprint" {
		return nil, fmt.Errorf("footprintlib: %s: root is %q, want \"footprint\"", filePath, root.Head())
	}
	if len(root.Children) < 2 || root.Children[1].Kind != kicad.KindAtom {
		return nil, fmt.Errorf("footprintlib: %s: footprint node missing its name argument", filePath)
	}

	name := kicad.AtomValue(root.Children[1])
	libDir := path.Base(path.Dir(filePath))
	library := strings.TrimSuffix(libDir, ".pretty")

	fp := &Footprint{
		ID:         library + ":" + name,
		Library:    library,
		Name:       name,
		SourceFile: filePath,
		root:       root,
	}

	if d := root.Child("descr"); d != nil && len(d.Children) >= 2 {
		fp.Description = kicad.AtomValue(d.Children[1])
	}
	if t := root.Child("tags"); t != nil && len(t.Children) >= 2 {
		fp.Tags = strings.Fields(kicad.AtomValue(t.Children[1]))
	}
	if a := root.Child("attr"); a != nil {
		for _, c := range a.Children[1:] {
			if c.Kind == kicad.KindAtom {
				fp.Attrs = append(fp.Attrs, kicad.AtomValue(c))
			}
		}
	}
	for _, c := range root.Children {
		if c.Kind == kicad.KindList && c.Head() == "pad" {
			fp.PadCount++
		}
	}

	return fp, nil
}
