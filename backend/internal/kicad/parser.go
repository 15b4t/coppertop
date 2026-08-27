package kicad

import (
	"context"
	"fmt"
)

// MaxSourceBytes and MaxDepth are the ingest guards from §7.1.
const (
	MaxSourceBytes = 64 * 1024 * 1024
	MaxDepth       = 128
)

// Document is a fully parsed .kicad_pcb file: the lossless root node plus
// any bytes after its closing paren (typically a trailing newline).
type Document struct {
	Root     *Node
	Trailing string
}

// Parse parses src as a .kicad_pcb file: ParseAs with the root head pinned
// to "kicad_pcb". Kept as the board-ingest entrypoint in its own right so
// the upload path keeps its safety property -- a schematic or a footprint
// library file cannot be accepted as a board just because it happens to
// share the grammar.
func Parse(ctx context.Context, src string) (*Document, error) {
	return ParseAs(ctx, src, RootKiCadPCB)
}

// The root list heads this grammar is used for. The lexer and the
// list-parsing algorithm are entirely format-agnostic; the root head is the
// only thing that distinguishes these files at the syntax level, which is
// why generalizing it (rather than reimplementing the grammar per format)
// is all that is needed to read them.
const (
	RootKiCadPCB  = "kicad_pcb" // .kicad_pcb board file
	RootKiCadSch  = "kicad_sch" // .kicad_sch schematic file
	RootFootprint = "footprint" // .kicad_mod footprint library file
)

// ParseAs parses src into a lossless Document, enforcing the §7.1 guards:
// max size, max nesting depth, max token count, and context cancellation.
// The root list's head must equal wantRoot; pass "" to accept any head.
// Callers wanting a 10s timeout should pass a context created with
// context.WithTimeout.
//
// wantRoot is a plain string parameter rather than an injected strategy
// because nothing here is polymorphic -- the format difference between a
// board, a schematic and a footprint file, as far as this grammar is
// concerned, is exactly one atom.
func ParseAs(ctx context.Context, src, wantRoot string) (*Document, error) {
	if len(src) > MaxSourceBytes {
		return nil, fmt.Errorf("kicad: source exceeds max size %d bytes", MaxSourceBytes)
	}

	p := &parser{lex: newLexer(src), ctx: ctx}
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
	if wantRoot != "" && root.Head() != wantRoot {
		return nil, fmt.Errorf("kicad: unsupported file: first token is %q, want %q", root.Head(), wantRoot)
	}

	// parseList already advanced past the closing ")", so p.tok is already
	// the token that follows the top-level list.
	if p.tok.kind != tokEOF {
		return nil, fmt.Errorf("kicad: unexpected content after the top-level list")
	}

	return &Document{Root: root, Trailing: p.tok.leading}, nil
}

type parser struct {
	lex *lexer
	tok token
	ctx context.Context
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
// leaving p.tok positioned at the token immediately after the value.
func (p *parser) parseValue(depth int) (*Node, error) {
	switch p.tok.kind {
	case tokAtom:
		n := &Node{Kind: KindAtom, Raw: p.tok.raw, Leading: p.tok.leading}
		if err := p.advance(); err != nil {
			return nil, err
		}
		return n, nil
	case tokLParen:
		return p.parseList(depth)
	default:
		return nil, fmt.Errorf("kicad: unexpected token inside list")
	}
}

// parseList parses a "(" ... ")" form. p.tok must be the "(" on entry; on
// return p.tok is the token immediately after the closing ")".
func (p *parser) parseList(depth int) (*Node, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("kicad: max nesting depth %d exceeded", MaxDepth)
	}

	n := &Node{Kind: KindList, Leading: p.tok.leading}
	if err := p.advance(); err != nil { // consume "("
		return nil, err
	}

	for {
		switch p.tok.kind {
		case tokRParen:
			n.Trailing = p.tok.leading
			if err := p.advance(); err != nil { // consume ")"
				return nil, err
			}
			return n, nil
		case tokEOF:
			return nil, fmt.Errorf("kicad: unexpected end of input inside list")
		default:
			child, err := p.parseValue(depth + 1)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
	}
}
