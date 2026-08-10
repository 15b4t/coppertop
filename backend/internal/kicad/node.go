// Package kicad implements the lossless S-expression tree for .kicad_pcb
// files: lexer, parser, serializer, and the version allowlist. See
// docs/architecture_phase_01.md §5.2 for the format contract.
package kicad

// Kind distinguishes an S-expression list from a leaf atom.
type Kind uint8

// The two Kind values: a list node or an atom node.
const (
	KindList Kind = iota
	KindAtom
)

// Node is one element of the lossless syntax tree. Atoms keep their exact
// source text (including quotes and escapes) so untouched values round-trip
// byte-for-byte; only nodes the system actually mutates get parsed to
// float64, and only at the point of mutation.
//
// Leading/Trailing preserve the exact original inter-token bytes (spaces,
// newlines, indentation) rather than reconstructing KiCad's own formatting
// rules from scratch: Leading is the raw source text immediately before
// this node starts (after the previous sibling, or after the parent's "("
// for a first child); Trailing (KindList only) is the raw source text
// between the last child and this list's closing ")". This makes byte-exact
// round-trip (T-1) hold by construction for anything the tree doesn't
// mutate, instead of depending on a guessed pretty-printer — see OQ-1 in
// docs/architecture_phase_01.md §11.
type Node struct {
	Kind     Kind
	Raw      string  // KindAtom only: exact source text
	Children []*Node // KindList only
	Leading  string
	Trailing string // KindList only
}

// Head returns the first child's raw text for a list node, e.g. "footprint",
// "at", "pad". It returns "" for atoms and empty lists.
func (n *Node) Head() string {
	if n.Kind != KindList || len(n.Children) == 0 {
		return ""
	}
	return n.Children[0].Raw
}

// Child returns the first direct list-child whose Head() equals head, or
// nil if none matches.
func (n *Node) Child(head string) *Node {
	for _, c := range n.Children {
		if c.Kind == KindList && c.Head() == head {
			return c
		}
	}
	return nil
}
