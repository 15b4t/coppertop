package schsession

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// findLibSymbols returns the document's top-level `(lib_symbols ...)`
// cache node, or the nil Node if none exists yet.
func findLibSymbols(root kicad.Node) kicad.Node {
	return root.Child("lib_symbols")
}

// hasLibSymbol reports whether id already has a cached definition in
// root's own `(lib_symbols ...)` block.
func hasLibSymbol(root kicad.Node, id string) bool {
	libSymbols := findLibSymbols(root)
	if libSymbols.IsNil() {
		return false
	}
	for c := range libSymbols.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "symbol" || c.NumChildren() < 2 {
			continue
		}
		if kicad.AtomValue(c.ChildAt(1)) == id {
			return true
		}
	}
	return false
}

// ensureLibSymbols returns root's own `(lib_symbols ...)` node, creating an
// empty one and inserting it as root's first child if none exists yet --
// verified real position (backend/testdata/schematics/*.kicad_sch): every
// real corpus file's lib_symbols block is the first top-level child after
// (version)/(generator)/(uuid)/(paper), so a brand-new one is inserted
// right after the last of whichever of those this document actually has,
// falling back to the very front if it has none of them either (a document
// this minimal has never been observed in this project's own corpus, but
// must still not panic).
func ensureLibSymbols(doc *kicad.Document) kicad.Node {
	root := doc.Root()
	if existing := findLibSymbols(root); !existing.IsNil() {
		return existing
	}

	node := doc.List("\n  ", doc.Atom("", "lib_symbols"))
	node.SetTrailing("\n  ")

	insertAfter := -1
	for i, c := range root.ChildrenIdx() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "version", "generator", "uuid", "paper", "title_block":
			insertAfter = i
		}
	}
	if insertAfter >= 0 {
		kicad.InsertChildAt(root, node, insertAfter+1)
	} else {
		kicad.InsertChildAt(root, node, 0)
	}
	return node
}
