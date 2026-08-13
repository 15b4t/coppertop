package footprintlib

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// Instantiate returns a fresh, deep-cloned copy of footprint id's node
// subtree, ready for a caller to splice into a board's AST -- this is what
// the (separate, later) CREATE_FOOTPRINT wiring step needs. Its
// library-id argument is rewritten from the library file's own bare form
// (e.g. "R_0805_2012Metric") to the "Library:Name" form real placed-board
// footprints use (verified against backend/testdata/boards/medium.kicad_pcb,
// e.g. (footprint "otter:R_0402" ...)).
//
// This function deliberately does NOT:
//
//   - Assign any fresh identity. It does not call kicad.NewUUID and does
//     not touch any (uuid ...)/(tstamp ...) node -- see IdentityNodes.
//     Identity assignment stays the caller's job, the same division of
//     responsibility internal/kicad/create.go's NewSegment/NewVia already
//     establish (they take a caller-supplied identity string rather than
//     generating one internally).
//   - Add board-placement fields: no (at X Y), no top-level identity node
//     for the footprint itself (verified: no real library file has one --
//     that's only ever assigned once a footprint is placed on a board),
//     no (path ...). Those are placement decisions for the wiring step.
//   - Strip library-file-only fields -- (version ...), (generator ...),
//     (tedit ...) -- that a placed board footprint doesn't carry. Whether
//     to strip them is also a wiring-step decision, not this package's.
//
// Returns ErrNotFound if id doesn't name a footprint in the library
// (R-LIB-4): the caller must treat that as a visible, non-destructive gap,
// never silently skip or substitute a different footprint.
func (lib *Library) Instantiate(id string) (*kicad.Node, error) {
	fp, ok := lib.byID[id]
	if !ok {
		return nil, ErrNotFound
	}

	clone := cloneNode(fp.root)
	if len(clone.Children) >= 2 && clone.Children[1].Kind == kicad.KindAtom {
		clone.Children[1] = &kicad.Node{
			Kind:    kicad.KindAtom,
			Raw:     `"` + fp.ID + `"`,
			Leading: clone.Children[1].Leading,
		}
	}
	return clone, nil
}

// IdentityNodes returns every (uuid ...) / (tstamp ...) list node found
// anywhere within subtree, in document order, for a caller to walk and
// overwrite with a freshly generated identity -- kicad.NewUUID(), styled
// via kicad.DetectIdentityStyle against the *target board* the subtree is
// being inserted into (not the library file's own style, which is
// meaningless once spliced into a different document). This package
// deliberately never generates or assigns identity itself; see
// Instantiate's doc comment for why.
//
// Real library footprints don't always carry an identity node on every
// sub-element: verified against Package_SO.pretty's older-style files
// (e.g. SOIC-8_3.9x4.9mm_P1.27mm.kicad_mod), whose fp_text nodes have no
// (tstamp) at all. Those sub-elements are simply absent from the returned
// slice -- whether the wiring step needs to add one there is that step's
// decision, not this package's.
//
// Also note: a library footprint's own top-level node never carries an
// identity node at all (verified across every seed file) -- that field is
// only ever assigned once a footprint is placed on a board, so the wiring
// step must add a new one for the footprint itself, not just overwrite an
// existing one the way it can for sub-elements.
func IdentityNodes(subtree *kicad.Node) []*kicad.Node {
	var out []*kicad.Node
	collectIdentityNodes(subtree, &out)
	return out
}

func collectIdentityNodes(n *kicad.Node, out *[]*kicad.Node) {
	if n == nil || n.Kind != kicad.KindList {
		return
	}
	if h := n.Head(); h == "uuid" || h == "tstamp" {
		*out = append(*out, n)
		return
	}
	for _, c := range n.Children {
		collectIdentityNodes(c, out)
	}
}

// cloneNode deep-copies a *kicad.Node tree so every Footprint's stored
// root can be shared read-only across calls: Instantiate never mutates the
// library's own copy.
func cloneNode(n *kicad.Node) *kicad.Node {
	if n == nil {
		return nil
	}
	c := &kicad.Node{Kind: n.Kind, Raw: n.Raw, Leading: n.Leading, Trailing: n.Trailing}
	if n.Children != nil {
		c.Children = make([]*kicad.Node, len(n.Children))
		for i, ch := range n.Children {
			c.Children[i] = cloneNode(ch)
		}
	}
	return c
}
