package symbollib

import (
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Instantiate returns a fresh, deep copy of symbol id's own definition
// subtree (the `(symbol "Name" (property ...) (symbol "Name_0_1" ...) ...)`
// node), allocated in dst and ready for a caller to splice into a target
// schematic's own `(lib_symbols ...)` cache -- this is what CREATE_SYMBOL
// needs on the first placement of a given symbol type in a document (Δ2:
// the embedded cache is authoritative, so a schematic must carry its own
// copy of every definition it references, not just a reference into this
// package's library).
//
// Its own name atom is rewritten from the library file's bare form (e.g.
// "R") to the "Library:Name" form real placed schematics use for both a
// symbol instance's lib_id and its own lib_symbols cache key (verified
// against backend/testdata/schematics/complex_hierarchy.kicad_sch, e.g.
// `(symbol "complex_hierarchy_schlib:GND" ...)`) -- same rewrite
// footprintlib.Instantiate already does for footprints.
//
// For a "derived" symbol (Symbol.graphicsSource != its own root -- see that
// field's doc comment), the graphics-donor ancestor's own nested unit
// sub-blocks are cloned in and relabeled from "Ancestor_U_S" to "Name_U_S",
// producing a single self-contained node with no `(extends ...)` reference
// at all -- a deliberate flattening, not a guess: whether real KiCad's own
// *embedded* lib_symbols cache preserves `(extends ...)` for a derived
// symbol (as opposed to the library-file-only form this package's seed
// data shows) is a real, unverified file-format fact (none of this
// project's own corpus schematics contain a single derived symbol to check
// against, confirmed by direct grep). Producing a self-contained,
// flattened node sidesteps needing that fact at all, at the disclosed cost
// of this platform's own placed-and-saved output not being a byte-exact
// match for what real KiCad's eeschema would have written for the same
// derived symbol -- an explicit, narrower version of the same "this
// platform's own consistent format for newly-created nodes" latitude
// internal/kicad's other New* constructors already take (see e.g.
// NewSegment's doc comment).
//
// dst is required for the same arena-copy reason footprintlib.Instantiate
// documents: a Node is a cursor into one Document's arena, so a subtree
// read from a library file has to be copied across via
// kicad.Document.CopyFrom before it can be linked into a different
// document's tree.
//
// This function deliberately does NOT assign any placement fields --
// (at ...), (unit ...), (mirror ...), a fresh top-level (uuid ...) for a
// placed *instance*, or per-pin placed-instance (pin "N" (uuid ...))
// entries. Those belong to a separate placed-instance node entirely (see
// internal/kicad's NewSymbolInstance) -- a definition-cache entry and a
// placed instance are two distinct real nodes in a real schematic file
// (Δ2), not one node wearing two hats the way a placed footprint's single
// node is on the PCB side.
//
// Returns ErrNotFound if id doesn't name a symbol in the library (R-LIB-9):
// the caller must treat that as a visible, non-destructive gap.
func (lib *Library) Instantiate(dst *kicad.Document, id string) (kicad.Node, error) {
	sym, ok := lib.byID[id]
	if !ok {
		return kicad.Node{}, ErrNotFound
	}

	clone := dst.CopyFrom(sym.root)
	if name := clone.ChildAt(1); !name.IsNil() && name.Kind() == kicad.KindAtom {
		name.SetRaw(`"` + sym.ID + `"`)
	}

	if sym.graphicsSource == sym.root {
		// Not derived: sym.root already carries its own real unit sub-blocks
		// (cloned above along with everything else), nothing further to do.
		return clone, nil
	}

	// Derived: strip the now-cloned (extends ...) marker (its target isn't
	// present in dst and never will be -- see doc comment above) and splice
	// in the ancestor's real graphics, relabeled to this symbol's own name.
	if ext := clone.Child("extends"); !ext.IsNil() {
		removeChildByIdentity(clone, ext)
	}
	oldPrefix := sym.graphicsSourceName + "_"
	newPrefix := sym.Name + "_"
	for unitSub := range sym.graphicsSource.Children() {
		if unitSub.Kind() != kicad.KindList || unitSub.Head() != "symbol" || unitSub.NumChildren() < 2 {
			continue
		}
		unitClone := dst.CopyFrom(unitSub)
		if nameAtom := unitClone.ChildAt(1); !nameAtom.IsNil() && nameAtom.Kind() == kicad.KindAtom {
			subName := unquote(nameAtom.Raw())
			if strings.HasPrefix(subName, oldPrefix) {
				nameAtom.SetRaw(`"` + newPrefix + strings.TrimPrefix(subName, oldPrefix) + `"`)
			}
		}
		clone.AppendChild(unitClone)
	}
	return clone, nil
}

// removeChildByIdentity removes the one child of parent equal to target
// (Node is a small comparable {doc, index} value, so == is exact node
// identity, not a text comparison) -- a small local helper rather than
// depending on kicad.RemoveChild, which removes a child of a *document
// root* specifically; this is a plain child removal from any list node.
func removeChildByIdentity(parent, target kicad.Node) {
	var kept []kicad.Node
	for c := range parent.Children() {
		if c == target {
			continue
		}
		kept = append(kept, c)
	}
	parent.SetChildren(kept)
}

// IdentityNodes returns every (uuid ...) list node found anywhere within
// subtree, in document order -- a definition-cache entry's own sub-symbol
// blocks carry no (uuid ...)/(tstamp ...) nodes at all (verified: no real
// library file's (symbol "Name_0_1" ...) sub-block has one; identity only
// ever appears on a *placed instance*, per Δ2), so unlike
// footprintlib.IdentityNodes this exists only for symmetry with that
// package's naming and is not expected to find anything when called on a
// freshly Instantiate'd definition subtree today. Kept as its own function
// (rather than assuming that invariant silently) so a future seed library
// that does carry one is still handled rather than ignored.
func IdentityNodes(subtree kicad.Node) []kicad.Node {
	var out []kicad.Node
	collectIdentityNodes(subtree, &out)
	return out
}

func collectIdentityNodes(n kicad.Node, out *[]kicad.Node) {
	if n.IsNil() || n.Kind() != kicad.KindList {
		return
	}
	if h := n.Head(); h == "uuid" || h == "tstamp" {
		*out = append(*out, n)
		return
	}
	for c := range n.Children() {
		collectIdentityNodes(c, out)
	}
}
