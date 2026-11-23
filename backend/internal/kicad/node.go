// Package kicad implements the lossless S-expression tree for .kicad_pcb,
// .kicad_sch and .kicad_mod files: lexer, parser, serializer, and the
// version allowlist. See docs/architecture/kicad-format-and-parsing.md's
// "The core guarantee: byte-exact round-trip" for the format contract, and
// arena.go for the memory representation.
package kicad

import "fmt"

// Kind distinguishes an S-expression list from a leaf atom.
type Kind uint8

// The two Kind values: a list node or an atom node.
const (
	KindList Kind = iota
	KindAtom
)

// Node is a cursor onto one element of a Document's lossless syntax tree.
//
// Atoms keep their exact source text (including quotes and escapes) so
// untouched values round-trip byte-for-byte; only nodes the system actually
// mutates get parsed to float64, and only at the point of mutation.
//
// Leading/Trailing preserve the exact original inter-token bytes (spaces,
// newlines, indentation) rather than reconstructing KiCad's own formatting
// rules from scratch: Leading is the raw source text immediately before this
// node starts (after the previous sibling, or after the parent's "(" for a
// first child); Trailing (KindList only) is the raw source text between the
// last child and this list's closing ")". This makes byte-exact round-trip
// (T-1) hold by construction for anything the tree doesn't mutate, instead
// of depending on a guessed pretty-printer -- see OQ-1 in
// docs/history/plan/phase_01.md §11.
//
// A Node is a small value (a document pointer and an arena index), not a
// heap object: copy it freely, compare two with == to test node identity,
// and pass it by value. The node data itself lives in the Document's arena,
// so a Node stays valid as the arena grows -- but it is only meaningful
// together with the Document it came from.
//
// The zero Node is the "no such node" value, returned by Child and
// ChildAt on a miss, and reported by IsNil. Query methods (Kind, Head,
// NumChildren, Child, Children) are safe on it and report emptiness; the
// text accessors and every mutator panic rather than silently reading or
// writing nothing.
type Node struct {
	d *Document
	i int32
}

// IsNil reports whether n is the zero Node -- the "no such node" value.
func (n Node) IsNil() bool { return n.d == nil }

// Doc returns the Document n belongs to, or nil for the zero Node. Needed
// wherever a caller holding only a node must build a sibling for it.
func (n Node) Doc() *Document { return n.d }

// rec returns n's arena record. It must be called freshly on each access
// and its result never held across an allocation: see Document.alloc.
func (n Node) rec() *nodeRec {
	if n.d == nil {
		panic("kicad: operation on a nil Node")
	}
	return &n.d.nodes[n.i]
}

// tailOf, nextOf and setNextOf name the two arena/ring fields the child-list
// mutators below thread through repeatedly (nodeRec.tail, nodeRec.nextSibling
// -- see arena.go's "Why the child list is circular"). These are Document
// methods taking a plain index, not Node methods, since the index they
// operate on is frequently a different node than any receiver Node in scope
// (a sibling, a ring's tail, ...) -- binding them to an unrelated receiver
// would only be confusing, not shorter.
func (d *Document) tailOf(i int32) int32    { return d.nodes[i].tail }
func (d *Document) nextOf(i int32) int32    { return d.nodes[i].nextSibling }
func (d *Document) setNextOf(i, next int32) { d.nodes[i].nextSibling = next }
func (d *Document) setTailOf(i, tail int32) { d.nodes[i].tail = tail }

// Kind reports whether n is a list or an atom. The zero Node reports
// KindList, matching an empty list, so a walk over a missing subtree is a
// no-op rather than a panic.
func (n Node) Kind() Kind {
	if n.d == nil {
		return KindList
	}
	if n.d.tailOf(n.i) == atomRec {
		return KindAtom
	}
	return KindList
}

// Raw returns an atom's exact source text, including any quotes and
// backslash escapes. It is "" for a list.
func (n Node) Raw() string {
	r := n.rec()
	if r.tail != atomRec {
		return ""
	}
	return n.d.text(r.bodyStart, r.bodyEnd)
}

// Leading returns the exact source bytes immediately before n.
func (n Node) Leading() string {
	r := n.rec()
	return n.d.text(r.leadStart, r.leadEnd)
}

// Trailing returns a list's exact source bytes between its last child and
// its closing ")". It is "" for an atom.
func (n Node) Trailing() string {
	r := n.rec()
	if r.tail == atomRec {
		return ""
	}
	return n.d.text(r.bodyStart, r.bodyEnd)
}

// SetRaw replaces an atom's exact source text. The new text is interned
// into the document; Leading is untouched, so nothing else in the file's
// formatting shifts (see T-2).
func (n Node) SetRaw(raw string) {
	if n.rec().tail != atomRec {
		panic("kicad: SetRaw on a list node")
	}
	bs, be := n.d.intern(raw)
	rec := &n.d.nodes[n.i]
	rec.bodyStart, rec.bodyEnd = bs, be
}

// SetLeading replaces the exact source bytes immediately before n.
func (n Node) SetLeading(leading string) {
	_ = n.rec()
	ls, le := n.d.intern(leading)
	rec := &n.d.nodes[n.i]
	rec.leadStart, rec.leadEnd = ls, le
}

// SetTrailing replaces a list's bytes between its last child and its ")".
func (n Node) SetTrailing(trailing string) {
	if n.rec().tail == atomRec {
		panic("kicad: SetTrailing on an atom node")
	}
	ts, te := n.d.intern(trailing)
	rec := &n.d.nodes[n.i]
	rec.bodyStart, rec.bodyEnd = ts, te
}

// first returns the index of n's first child, or noNode. The child list is
// a ring whose stored end is the *last* child, so the first child is the
// one the last points back at (see arena.go).
func (n Node) first() int32 {
	t := n.d.tailOf(n.i)
	if t < 0 { // noNode or atomRec: no children either way
		return noNode
	}
	return n.d.nextOf(t)
}

// Head returns the first child's raw text for a list node, e.g. "footprint",
// "at", "pad". It returns "" for atoms, empty lists and the zero Node.
func (n Node) Head() string {
	if n.d == nil {
		return ""
	}
	f := n.first()
	if f == noNode {
		return ""
	}
	return Node{d: n.d, i: f}.Raw()
}

// NumChildren returns the number of direct children of a list node: 0 for
// an atom, an empty list, or the zero Node.
//
// This walks the child ring, so prefer Children() when iterating and reserve
// NumChildren for the small-arity bounds checks the file format's own node
// shapes need (a (start X Y) has three children, not thousands).
func (n Node) NumChildren() int {
	if n.d == nil {
		return 0
	}
	tail := n.d.tailOf(n.i)
	if tail < 0 {
		return 0
	}
	count := 1
	for c := n.d.nextOf(tail); c != tail; c = n.d.nextOf(c) {
		count++
	}
	return count
}

// ChildAt returns the i'th direct child (0-based), or the zero Node if i is
// out of range.
//
// This walks the child ring, so it is O(i). Every use in this codebase is a
// small constant index into a fixed node shape -- ChildAt(1) and ChildAt(2)
// of an (at X Y) or (start X Y) -- which is what makes a linked
// representation safe here. Do not build an indexed loop over a long child
// list on top of it; use Children() or ChildrenFrom() instead.
func (n Node) ChildAt(i int) Node {
	if n.d == nil || i < 0 {
		return Node{}
	}
	tail := n.d.tailOf(n.i)
	if tail < 0 {
		return Node{}
	}
	c := n.d.nextOf(tail)
	for ; i > 0; i-- {
		if c == tail {
			return Node{} // past the end
		}
		c = n.d.nextOf(c)
	}
	return Node{d: n.d, i: c}
}

// Children iterates n's direct children in order, allocation-free:
//
//	for c := range n.Children() { ... }
//
// # Mutating while iterating
//
// The iterator reads each child's next link before yielding it, so removing
// or replacing the child currently being visited is safe. Restructuring the
// rest of the list mid-iteration is NOT: in particular, removing the list's
// *last* child while iterating leaves the iterator holding a stale end
// marker. Build up the change and apply it after the loop (SetChildren), or
// break out of the loop immediately after mutating -- which is what the two
// call sites that mutate at all do.
//
// This is not left to trust: the loop below counts its steps and panics
// rather than spinning forever if the ring it is walking has been
// restructured underneath it. A panic is a diagnosable bug report; a
// silently hung goroutine holding a write lease is not.
func (n Node) Children() func(func(Node) bool) {
	return n.ChildrenFrom(0)
}

// ChildrenFrom iterates n's direct children from index skip onward -- the
// replacement for the old Children[1:] slicing, used to walk a list's
// arguments while skipping its head atom. See Children for the
// mutate-while-iterating rules.
func (n Node) ChildrenFrom(skip int) func(func(Node) bool) {
	return func(yield func(Node) bool) {
		if n.d == nil {
			return
		}
		tail := n.d.tailOf(n.i)
		if tail < 0 {
			return
		}
		c := n.d.nextOf(tail)
		for ; skip > 0; skip-- {
			if c == tail {
				return
			}
			c = n.d.nextOf(c)
		}
		// No list can hold more children than the arena has nodes, so this
		// bound is never reached by a well-formed ring; it only fires if the
		// ring was restructured mid-iteration. One increment and one compare
		// per child is immaterial next to the work any real body does.
		budget := len(n.d.nodes) + 1
		for {
			next := n.d.nextOf(c)
			if !yield(Node{d: n.d, i: c}) {
				return
			}
			if c == tail {
				return
			}
			c = next
			budget--
			if budget <= 0 {
				panic("kicad: child list restructured while being iterated (see Node.Children)")
			}
		}
	}
}

// Child returns the first direct list-child whose Head() equals head, or
// the zero Node if none matches.
func (n Node) Child(head string) Node {
	for c := range n.Children() {
		if c.Kind() == KindList && c.Head() == head {
			return c
		}
	}
	return Node{}
}

// AppendChild appends child as n's last child, in O(1). child must belong to
// the same Document and must not already be attached elsewhere in the tree.
func (n Node) AppendChild(child Node) {
	n.mustList("AppendChild")
	n.mustSameDoc(child, "AppendChild")
	tail := n.d.tailOf(n.i)
	if tail == noNode {
		n.d.setNextOf(child.i, child.i) // ring of one
		n.d.setTailOf(n.i, child.i)
		return
	}
	n.d.setNextOf(child.i, n.d.nextOf(tail)) // -> old first
	n.d.setNextOf(tail, child.i)
	n.d.setTailOf(n.i, child.i)
}

// InsertChildAt inserts child so that it becomes n's index'th child. An
// index at or past the end appends. This is RemoveChild's inverse: the same
// Node re-inserted at the index it was removed from reproduces the
// pre-removal bytes exactly, since its own Leading is untouched.
func (n Node) InsertChildAt(child Node, index int) {
	n.mustList("InsertChildAt")
	n.mustSameDoc(child, "InsertChildAt")
	tail := n.d.tailOf(n.i)
	if tail == noNode || index >= n.NumChildren() {
		n.AppendChild(child)
		return
	}
	if index <= 0 {
		// New first child: splice in after the tail, leaving tail alone.
		n.d.setNextOf(child.i, n.d.nextOf(tail))
		n.d.setNextOf(tail, child.i)
		return
	}
	prev := n.d.nextOf(tail)
	for i := 1; i < index; i++ {
		prev = n.d.nextOf(prev)
	}
	n.d.setNextOf(child.i, n.d.nextOf(prev))
	n.d.setNextOf(prev, child.i)
}

// RemoveChild detaches target from n's children (by node identity, not by
// value equality) and returns the index it was removed from, so an inverse
// can re-insert it at the exact same position with InsertChildAt. ok is
// false if target is not a direct child of n.
//
// Only the links change: target's own subtree, Leading included, is left
// untouched, so re-inserting it later (undo) reproduces the exact original
// bytes at that position without needing to be reconstructed.
func (n Node) RemoveChild(target Node) (index int, ok bool) {
	n.mustList("RemoveChild")
	if target.IsNil() || target.d != n.d {
		return -1, false
	}
	tail := n.d.tailOf(n.i)
	if tail == noNode {
		return -1, false
	}
	prev := tail
	i := 0
	for {
		c := n.d.nextOf(prev)
		if c == target.i {
			if c == prev { // the only child
				n.d.setTailOf(n.i, noNode)
			} else {
				n.d.setNextOf(prev, n.d.nextOf(c))
				if c == tail {
					n.d.setTailOf(n.i, prev)
				}
			}
			n.d.setNextOf(c, noNode)
			return i, true
		}
		if c == tail {
			return -1, false
		}
		prev = c
		i++
	}
}

// TruncateChildren drops all children at index keep and beyond, leaving n
// with exactly keep children (fewer, if it had fewer to begin with).
func (n Node) TruncateChildren(keep int) {
	n.mustList("TruncateChildren")
	tail := n.d.tailOf(n.i)
	if tail == noNode {
		return
	}
	if keep <= 0 {
		n.d.setTailOf(n.i, noNode)
		return
	}
	first := n.d.nextOf(tail)
	c := first
	for i := 1; i < keep; i++ {
		if c == tail {
			return // already shorter than keep
		}
		c = n.d.nextOf(c)
	}
	n.d.setNextOf(c, first)
	n.d.setTailOf(n.i, c)
}

// SetChildren replaces n's children with exactly the given nodes, in order.
// Every node must belong to the same Document.
func (n Node) SetChildren(children []Node) {
	n.mustList("SetChildren")
	n.d.setTailOf(n.i, noNode)
	for _, c := range children {
		n.AppendChild(c)
	}
}

func (n Node) mustList(op string) {
	if n.rec().tail == atomRec {
		panic(fmt.Sprintf("kicad: %s on an atom node", op))
	}
}

func (n Node) mustSameDoc(child Node, op string) {
	if child.IsNil() {
		panic(fmt.Sprintf("kicad: %s: child is nil", op))
	}
	if child.d != n.d {
		panic(fmt.Sprintf("kicad: %s: child belongs to a different document", op))
	}
}

// LastChild returns n's last direct child, or the zero Node if it has none.
// O(1): the child ring stores its own tail (see arena.go), which is what
// makes matching a new sibling's indentation to the existing last child
// cheap on the root of a board with a million children.
func (n Node) LastChild() Node {
	if n.d == nil {
		return Node{}
	}
	tail := n.d.tailOf(n.i)
	if tail < 0 {
		return Node{}
	}
	return Node{d: n.d, i: tail}
}

// ChildrenIdx iterates n's direct children with their index, for the callers
// that need the position as well as the node:
//
//	for i, c := range n.ChildrenIdx() { ... }
func (n Node) ChildrenIdx() func(func(int, Node) bool) {
	return func(yield func(int, Node) bool) {
		i := 0
		for c := range n.Children() {
			if !yield(i, c) {
				return
			}
			i++
		}
	}
}
