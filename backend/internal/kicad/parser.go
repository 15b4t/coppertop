package kicad

import (
	"context"
	"fmt"
)

// MaxSourceBytes and MaxDepth are the ingest guards described in
// docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening".
//
// MaxSourceBytes is set by what the arena representation (arena.go) makes
// affordable to hold resident for a whole open session, not an arbitrary
// round number -- real boards have needed the current cap, so it isn't
// theoretical headroom.
//
// The other guard, MaxDepth, bounds adversarial input independently of
// MaxSourceBytes: it is a stack-overflow guard against hostile nesting, not
// a capacity knob, so it is deliberately not scaled up alongside
// MaxSourceBytes -- real files nest nowhere near this deep. maxTokens (see
// lexer.go) binds first on pathological input regardless, since a file of
// nothing but "(" is almost entirely tokens.
//
// The per-account storage quota (migrations/0002_accounts.sql) is the other
// limit a large board runs into.
const (
	MaxSourceBytes = 128 * 1024 * 1024
	MaxDepth       = 128
)

// The root list heads this grammar is used for. The lexer and the
// list-parsing algorithm are entirely format-agnostic; the root head is the
// only thing that distinguishes these files at the syntax level, which is
// why generalizing it (rather than reimplementing the grammar per format)
// is all that is needed to read them.
const (
	RootKiCadPCB       = "kicad_pcb"        // .kicad_pcb board file
	RootKiCadSch       = "kicad_sch"        // .kicad_sch schematic file
	RootFootprint      = "footprint"        // .kicad_mod footprint library file
	RootKiCadSymbolLib = "kicad_symbol_lib" // .kicad_sym symbol library file
	RootExport         = "export"           // kicad-cli `sch export netlist --format kicadsexpr` output
)

// Parse parses src into a lossless Document, enforcing the ingest guards:
// max size, max nesting depth, max token count, and context cancellation.
// The root list's head must equal wantRoot; pass "" to accept any head.
// Callers wanting a 10s timeout should pass a context created with
// context.WithTimeout.
//
// wantRoot is a plain string parameter rather than an injected strategy
// because nothing here is polymorphic -- the format difference between a
// board, a schematic and a footprint file, as far as this grammar is
// concerned, is exactly one atom. Prefer one of the ParseAsX wrappers below
// over calling this directly when wantRoot is a fixed, known format --
// they're the same one line every one of those callers used to repeat.
func Parse(ctx context.Context, src, wantRoot string) (*Document, error) {
	if len(src) > MaxSourceBytes {
		return nil, fmt.Errorf("kicad: source exceeds max size %d bytes", MaxSourceBytes)
	}

	d := &Document{src: src, srcLen: uint32(len(src)), root: noNode}
	// Reserve the arena up front from a corpus-measured node density, so a
	// large board's node count doesn't cost a chain of doubling
	// reallocations. An underestimate is harmless -- append grows it -- so
	// the divisor is tuned to the sparse end: a large board, the one that
	// matters, needs no regrowth at all, while a dense small board pays one
	// cheap realloc.
	d.nodes = make([]nodeRec, 0, len(src)/9+16)

	p := &parser{lex: newLexer(src), ctx: ctx, d: d}
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.tok.kind != tokLParen {
		return nil, fmt.Errorf("kicad: expected a top-level list")
	}

	root, err := p.parseList(0)
	if err != nil {
		return nil, err
	}
	d.root = root
	if head := (Node{d: d, i: root}).Head(); wantRoot != "" && head != wantRoot {
		return nil, fmt.Errorf("kicad: unsupported file: first token is %q, want %q", head, wantRoot)
	}

	// parseList already advanced past the closing ")", so p.tok is already
	// the token that follows the top-level list.
	if p.tok.kind != tokEOF {
		return nil, fmt.Errorf("kicad: unexpected content after the top-level list")
	}
	d.trailStart, d.trailEnd = p.tok.leadStart, p.tok.leadEnd

	return d, nil
}

// ParseAsPCB parses src as a .kicad_pcb file: Parse with the root head
// pinned to "kicad_pcb". Kept as the board-ingest entrypoint in its own
// right so the upload path keeps its safety property -- a schematic or a
// footprint library file cannot be accepted as a board just because it
// happens to share the grammar.
func ParseAsPCB(ctx context.Context, src string) (*Document, error) {
	return Parse(ctx, src, RootKiCadPCB)
}

// ParseAsSchematic parses src as a .kicad_sch file: Parse with the root
// head pinned to "kicad_sch".
func ParseAsSchematic(ctx context.Context, src string) (*Document, error) {
	return Parse(ctx, src, RootKiCadSch)
}

// ParseAsFootprint parses src as a .kicad_mod footprint library file: Parse
// with the root head pinned to "footprint".
func ParseAsFootprint(ctx context.Context, src string) (*Document, error) {
	return Parse(ctx, src, RootFootprint)
}

// ParseAsSymbolLib parses src as a .kicad_sym symbol library file: Parse
// with the root head pinned to "kicad_symbol_lib".
func ParseAsSymbolLib(ctx context.Context, src string) (*Document, error) {
	return Parse(ctx, src, RootKiCadSymbolLib)
}

// ParseAsNetlistExport parses src as kicad-cli's `sch export netlist
// --format kicadsexpr` output: Parse with the root head pinned to "export".
func ParseAsNetlistExport(ctx context.Context, src string) (*Document, error) {
	return Parse(ctx, src, RootExport)
}

type parser struct {
	lex *lexer
	tok token
	ctx context.Context
	d   *Document
}

func (p *parser) advance() error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	t, err := p.lex.next()
	if err != nil {
		return err
	}
	p.tok = t
	return nil
}

// parseValue parses the current token as either an atom or a nested list,
// leaving p.tok positioned at the token immediately after the value, and
// returns the new node's arena index.
func (p *parser) parseValue(depth int) (int32, error) {
	switch p.tok.kind {
	case tokAtom:
		idx := p.d.alloc(nodeRec{
			leadStart: p.tok.leadStart, leadEnd: p.tok.leadEnd,
			bodyStart: p.tok.start, bodyEnd: p.tok.end,
			tail: atomRec, nextSibling: noNode,
		})
		if err := p.advance(); err != nil {
			return noNode, err
		}
		return idx, nil
	case tokLParen:
		return p.parseList(depth)
	default:
		return noNode, fmt.Errorf("kicad: unexpected token inside list")
	}
}

// parseList parses a "(" ... ")" form. p.tok must be the "(" on entry; on
// return p.tok is the token immediately after the closing ")".
//
// Children are linked into the parent's ring as they are parsed, tracking
// first and last locally rather than calling AppendChild: the root of
// testdata/boards/large.kicad_pcb has 36,125 direct children, so an append
// that had to find the tail would make ingest quadratic in that count --
// sum(1..36125) ~= 652M pointer chases to build one list.
func (p *parser) parseList(depth int) (int32, error) {
	if depth > MaxDepth {
		return noNode, fmt.Errorf("kicad: max nesting depth %d exceeded", MaxDepth)
	}

	idx := p.d.alloc(nodeRec{
		leadStart: p.tok.leadStart, leadEnd: p.tok.leadEnd,
		tail: noNode, nextSibling: noNode,
	})
	if err := p.advance(); err != nil { // consume "("
		return noNode, err
	}

	first, last := noNode, noNode
	for {
		switch p.tok.kind {
		case tokRParen:
			// The list's own body span holds its Trailing bytes.
			p.d.nodes[idx].bodyStart = p.tok.leadStart
			p.d.nodes[idx].bodyEnd = p.tok.leadEnd
			if last != noNode {
				p.d.nodes[last].nextSibling = first // close the ring
				p.d.nodes[idx].tail = last
			}
			if err := p.advance(); err != nil { // consume ")"
				return noNode, err
			}
			return idx, nil
		case tokEOF:
			return noNode, fmt.Errorf("kicad: unexpected end of input inside list")
		default:
			child, err := p.parseValue(depth + 1)
			if err != nil {
				return noNode, err
			}
			if first == noNode {
				first = child
			} else {
				p.d.nodes[last].nextSibling = child
			}
			last = child
		}
	}
}
