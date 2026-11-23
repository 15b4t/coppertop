package kicad

import "fmt"

// This file holds the memory representation of the lossless syntax tree.
//
// # Why the tree is a flat arena of integers
//
// The tree is the single largest thing a session keeps resident, and it is
// held for as long as a user has the board open. Measured on
// testdata/boards/large.kicad_pcb (56,284,471 bytes, 5,898,986 nodes), the
// previous representation -- one heap-allocated node per token, each holding
// three 16-byte string headers and a 24-byte children slice header, 80 bytes
// per node -- cost 531,165,472 bytes resident, 9.44x the file it described,
// of which 89% was the node structs themselves rather than any text. It also
// left 19,250,999 pointers for the garbage collector to trace on every cycle,
// per open session.
//
// Every one of those string headers pointed into the source text the Document
// already holds, so the same information fits in a pair of uint32 offsets.
// nodeRec below is 24 bytes and contains no pointers at all, which means the
// arena is a pointer-free span the collector skips entirely: the same board
// costs ~142MB and contributes zero pointers to trace.
//
// Note that this changes only the *encoding* of a span, never what a span is.
// Leading/Raw/Trailing still reproduce the exact original bytes, so byte-exact
// round-trip (T-1) holds by construction exactly as before -- see Node's doc
// comment and docs/history/plan/phase_01.md §11 OQ-1.
//
// # Text addressing
//
// All four offsets in a nodeRec live in one uint32 address space:
//
//   - off < len(src): the span is src[start:end] -- the original file's own
//     bytes, shared, never copied.
//   - off >= len(src): the span is exactly pool[off-len(src)], one whole
//     interned string, and the span's end offset is unused. Text that isn't
//     in the source file (a patched coordinate, a created footprint) is
//     always interned whole, never sliced, so one offset suffices and reads
//     stay allocation-free.
//
// A span never straddles the two, so there is no flag bit to keep in sync.
type nodeRec struct {
	leadStart, leadEnd uint32 // Leading: the exact bytes before this node
	bodyStart, bodyEnd uint32 // atom: Raw text. list: Trailing (bytes before ")")
	tail               int32  // last child's index; noNode; or atomRec for an atom
	nextSibling        int32  // next sibling, circular within one parent
}

// # Why the child list is circular
//
// A list's children form a singly-linked ring: tail names the *last* child,
// and the last child's nextSibling points back at the first. Appending is
// therefore O(1) -- splice after tail, move tail.
//
// The load-bearing reason is ingest, not editing: a real board's root list
// can hold tens of thousands of direct children, and appending each one by
// walking to find the tail would make building that list quadratic in
// child count. parseList sidesteps that by linking children locally as it
// goes instead (see parser.go), so strictly it does not need the ring --
// but every Create* does append to that same root at runtime, where a
// walk-to-tail is exactly the cost this ring makes O(1).
//
// Weigh that honestly if you are tempted to simplify: a plain first-child
// chain, without the ring, is not a latency problem for Create*'s
// append-at-runtime case, so it would also have been defensible and would
// not carry the mutate-while-iterating hazard documented on Node.Children.
// What the ring is NOT worth doing is storing a separate lastChild index:
// that costs a 7th field, pushing nodeRec from 24 to 28 bytes across every
// node in the arena, for information the ring already encodes.

const (
	// noNode is the absent-index sentinel: a list with no children at all.
	// This is an internal arena index, not the same thing as the exported
	// zero Node (Node{}, "no such node" -- see Node's own doc comment):
	// noNode never escapes this package, and a Node is never constructed
	// from it directly.
	noNode int32 = -1
	// atomRec in tail marks the record as an atom rather than a list. Kind
	// is stored this way, in a field an atom cannot use, so nodeRec stays
	// exactly 24 bytes with no bit-packing to get wrong: an atom has no
	// children by definition, so the field is free.
	atomRec int32 = -2
)

// Document is a fully parsed S-expression file: the arena holding its
// lossless syntax tree, the source text that tree's spans point into, and
// the interned text of anything the tree has since created or patched.
//
// A Document owns its nodes. A Node is a cursor into one Document (see
// node.go) and is only meaningful together with it, which is why nodes are
// obtained from the Document rather than constructed directly.
type Document struct {
	src    string   // original source bytes, never modified
	srcLen uint32   // len(src), hoisted: compared on every span read
	pool   []string // interned text not present in src, append-only
	nodes  []nodeRec

	// internCache is a small, recent-window dedup cache in front of pool:
	// see its type doc comment and intern's below for why it exists and
	// what it deliberately does not try to be.
	internCache internLRU

	root                 int32
	trailStart, trailEnd uint32 // bytes after the root's ")", e.g. a final newline
}

// NewDocument returns an empty Document whose spans will all be interned:
// used to build a tree from scratch rather than from a parsed file.
func NewDocument() *Document {
	return &Document{root: noNode}
}

// Root returns the document's root node.
func (d *Document) Root() Node {
	if d == nil || d.root == noNode {
		return Node{}
	}
	return Node{d: d, i: d.root}
}

// Trailing returns the exact bytes following the root list's closing paren
// (typically a single newline).
func (d *Document) Trailing() string { return d.text(d.trailStart, d.trailEnd) }

// Source returns the original source text the document was parsed from.
// Empty for a Document built from scratch.
func (d *Document) Source() string { return d.src }

// NumNodes reports how many nodes the arena holds -- the tree's real size,
// used by the memory-footprint regression test.
func (d *Document) NumNodes() int { return len(d.nodes) }

// text resolves one span. See the addressing rules in this file's header
// comment: a span is either a slice of src or one whole interned string.
func (d *Document) text(start, end uint32) string {
	if start < d.srcLen {
		return d.src[start:end]
	}
	if start == d.srcLen {
		return "" // the empty span, and the one src offset the pool skips
	}
	return d.pool[start-d.srcLen-1]
}

// intern stores s outside the source text and returns the span offsets that
// address it. The empty string is addressed without growing the pool.
//
// The pool starts at srcLen+1, not srcLen: offset srcLen is reserved for the
// empty span, which is also what a zero-length span at the very end of src
// encodes to. Without the +1, the first interned string would be
// indistinguishable from it.
//
// Checks internCache first: a repeated coordinate/angle string (the same
// footprint dragged back to the same spot, the same angle re-applied) would
// otherwise get a brand-new pool entry -- and therefore new resident bytes
// -- every single time, even though the pool never reclaims anything (see
// this file's own header comment and Session.Compact for the periodic fix
// to that). A cache hit reuses the ORIGINAL offset for that string rather
// than computing a fresh one, so every node whose text is s, however many
// times s has been interned, shares one pool entry.
func (d *Document) intern(s string) (start, end uint32) {
	if s == "" {
		return d.srcLen, d.srcLen
	}
	if off, ok := d.internCache.get(s); ok {
		return off, off
	}
	d.pool = append(d.pool, s)
	off := d.srcLen + uint32(len(d.pool))
	d.internCache.add(s, off)
	return off, off
}

// alloc appends one record to the arena and returns its index.
//
// Callers must address records as d.nodes[i] each time and never hold a
// *nodeRec across another alloc: the arena is a slice, so appending can move
// its backing array. Node cursors hold an index precisely so they stay valid
// across growth.
func (d *Document) alloc(rec nodeRec) int32 {
	if len(d.nodes) >= maxArenaNodes {
		panic("kicad: node arena exceeded its maximum size")
	}
	d.nodes = append(d.nodes, rec)
	return int32(len(d.nodes) - 1)
}

// maxArenaNodes keeps arena indices inside int32. It cannot be reached
// through parsing -- maxTokens is the binding limit there, and every token
// yields at most one node -- but Create*/Append have no token cap, so the
// bound is enforced at the one place nodes come into existence.
const maxArenaNodes = 1 << 30

// Atom returns a new atom node with the given leading whitespace and exact
// raw source text. Both are interned: nodes built this way carry text that
// is, by definition, not in the source file.
func (d *Document) Atom(leading, raw string) Node {
	ls, le := d.intern(leading)
	bs, be := d.intern(raw)
	return Node{d: d, i: d.alloc(nodeRec{
		leadStart: ls, leadEnd: le,
		bodyStart: bs, bodyEnd: be,
		tail: atomRec, nextSibling: noNode,
	})}
}

// List returns a new list node with the given leading whitespace and
// children, in order. Every child must already belong to d.
func (d *Document) List(leading string, children ...Node) Node {
	ls, le := d.intern(leading)
	ts, te := d.intern("")
	n := Node{d: d, i: d.alloc(nodeRec{
		leadStart: ls, leadEnd: le,
		bodyStart: ts, bodyEnd: te,
		tail: noNode, nextSibling: noNode,
	})}
	for _, c := range children {
		n.AppendChild(c)
	}
	return n
}

// CopyFrom deep-copies src's subtree -- which may belong to another
// Document -- into d, returning the new node. Used when a subtree crosses
// document boundaries, e.g. instantiating a footprint from a library file
// into a board. Text is interned into d, so the copy stays valid however
// long the source document lives.
func (d *Document) CopyFrom(src Node) Node {
	if src.IsNil() {
		return Node{}
	}
	if src.Kind() == KindAtom {
		return d.Atom(src.Leading(), src.Raw())
	}
	n := d.List(src.Leading())
	for c := range src.Children() {
		n.AppendChild(d.CopyFrom(c))
	}
	n.SetTrailing(src.Trailing())
	return n
}

// SetTrailingBytes sets the document's post-root trailing text. Used when
// building a document from scratch.
func (d *Document) SetTrailingBytes(s string) {
	d.trailStart, d.trailEnd = d.intern(s)
}

// SetRoot installs n as the document's root. n must belong to d.
func (d *Document) SetRoot(n Node) error {
	if n.IsNil() {
		return fmt.Errorf("kicad: SetRoot: node is nil")
	}
	if n.d != d {
		return fmt.Errorf("kicad: SetRoot: node belongs to a different document")
	}
	d.root = n.i
	return nil
}

// internLRUSize bounds internLRU's dedup window: the number of most
// recently interned distinct strings intern() will recognize and reuse
// rather than re-appending to pool.
//
// Deliberately small and recency-scoped, not a general dedup table: a real
// editing session's repeats are a handful of coordinates/angles for
// whichever few footprints the user is actively nudging, not thousands of
// distinct values needing a large table to catch. A general table would
// have to grow with the pool itself to stay useful as a session goes on,
// which defeats the purpose -- the periodic fix for the pool's own
// unbounded growth is Session.Compact (internal/session/compact.go), not
// a bigger cache here. 64 comfortably covers "the last several distinct
// values touched" at a fixed, negligible cost (a 64-entry map plus a
// same-size slice) regardless of document size.
const internLRUSize = 64

// internLRU is intern's fixed-capacity, evict-oldest lookup cache from an
// already-interned string to the pool offset it was given. See
// internLRUSize's comment for why this window is intentionally small.
// Zero value is ready to use.
type internLRU struct {
	index map[string]uint32 // interned string -> offset (== start == end; see intern)
	order []string          // insertion order, oldest first, for eviction
}

// get reports the offset s was last interned at, if s is still within the
// cache's recent window.
func (c *internLRU) get(s string) (off uint32, ok bool) {
	if c.index == nil {
		return 0, false
	}
	off, ok = c.index[s]
	return off, ok
}

// add records that s was interned at off, evicting the oldest entry first
// if the cache is already at internLRUSize. Callers must not add the same
// s twice without an intervening get miss for it (intern's own call
// pattern never does).
func (c *internLRU) add(s string, off uint32) {
	if c.index == nil {
		c.index = make(map[string]uint32, internLRUSize)
	}
	if len(c.order) >= internLRUSize {
		delete(c.index, c.order[0])
		c.order = c.order[1:]
	}
	c.index[s] = off
	c.order = append(c.order, s)
}
