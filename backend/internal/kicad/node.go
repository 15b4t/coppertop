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
type Node struct {
	Kind     Kind
	Raw      string  // KindAtom only: exact source text
	Children []*Node // KindList only
}

// Head returns the first child's raw text for a list node, e.g. "footprint",
// "at", "pad". It returns "" for atoms and empty lists.
func (n *Node) Head() string {
	if n.Kind != KindList || len(n.Children) == 0 {
		return ""
	}
	return n.Children[0].Raw
}
