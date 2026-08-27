package kicad

import "strings"

// Serialize writes doc back to source text. For any node the tree hasn't
// mutated, this reproduces the original bytes exactly, because Leading and
// Trailing already hold the real inter-token formatting (see Node's doc
// comment) rather than a reconstruction of it.
func Serialize(doc *Document) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	b.Grow(len(doc.src) + 64)
	writeNode(&b, doc.Root())
	b.WriteString(doc.Trailing())
	return b.String()
}

// SerializeNode writes a single node's subtree back to source text, without
// the document's post-root trailing bytes. Used to report or diff one
// object (a created segment, a library footprint) in isolation.
func SerializeNode(n Node) string {
	if n.IsNil() {
		return ""
	}
	var b strings.Builder
	writeNode(&b, n)
	return b.String()
}

func writeNode(b *strings.Builder, n Node) {
	if n.IsNil() {
		return
	}
	b.WriteString(n.Leading())
	if n.Kind() == KindAtom {
		b.WriteString(n.Raw())
		return
	}
	b.WriteByte('(')
	for c := range n.Children() {
		writeNode(b, c)
	}
	b.WriteString(n.Trailing())
	b.WriteByte(')')
}
