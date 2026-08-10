package kicad

import "strings"

// Serialize writes doc back to source text. For any node the tree hasn't
// mutated, this reproduces the original bytes exactly, because Leading and
// Trailing already hold the real inter-token formatting (see Node's doc
// comment) rather than a reconstruction of it.
func Serialize(doc *Document) string {
	var b strings.Builder
	writeNode(&b, doc.Root)
	b.WriteString(doc.Trailing)
	return b.String()
}

func writeNode(b *strings.Builder, n *Node) {
	b.WriteString(n.Leading)
	switch n.Kind {
	case KindAtom:
		b.WriteString(n.Raw)
	case KindList:
		b.WriteByte('(')
		for _, c := range n.Children {
			writeNode(b, c)
		}
		b.WriteString(n.Trailing)
		b.WriteByte(')')
	}
}
