package footprintlib

import (
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// maxSexprDepth mirrors internal/kicad's own MaxDepth guard (parser.go) --
// this package parses trusted, checked-in seed data rather than untrusted
// upload input, but there's no reason to drop the same adversarial-input
// guard just because the risk profile is lower here.
const maxSexprDepth = 128

// parseSExpr parses src as a single top-level S-expression list, returning
// the root *kicad.Node, the raw trailing bytes after its closing paren (if
// any -- typically a trailing newline), or an error. See doc.go for why
// this package doesn't just call kicad.Parse.
func parseSExpr(src string) (*kicad.Node, string, error) {
	p := &sexprParser{lex: &sexprLexer{src: src}}
	if err := p.advance(); err != nil {
		return nil, "", err
	}
	if p.tok.kind != tokLParenS {
		return nil, "", fmt.Errorf("footprintlib: expected a top-level list")
	}

	root, err := p.parseList(0)
	if err != nil {
		return nil, "", err
	}
	if p.tok.kind != tokEOFS {
		return nil, "", fmt.Errorf("footprintlib: unexpected content after the top-level list")
	}

	return root, p.tok.leading, nil
}

type sexprTokenKind uint8

const (
	tokLParenS sexprTokenKind = iota
	tokRParenS
	tokAtomS
	tokEOFS
)

// sexprToken and sexprLexer mirror internal/kicad/lexer.go's token/lexer
// exactly (see doc.go): same four token kinds, same quoted-atom
// backslash-escaping (bytes kept verbatim, not decoded), same bare-atom
// delimiting on whitespace/parens, same leading-whitespace capture per
// token so untouched source round-trips byte-for-byte.
type sexprToken struct {
	kind    sexprTokenKind
	raw     string // meaningful for tokAtomS only
	leading string
}

type sexprLexer struct {
	src string
	pos int
}

func (l *sexprLexer) next() (sexprToken, error) {
	leadingStart := l.pos
	for l.pos < len(l.src) && isSexprSpace(l.src[l.pos]) {
		l.pos++
	}
	leading := l.src[leadingStart:l.pos]

	if l.pos >= len(l.src) {
		return sexprToken{kind: tokEOFS, leading: leading}, nil
	}

	switch c := l.src[l.pos]; c {
	case '(':
		l.pos++
		return sexprToken{kind: tokLParenS, leading: leading}, nil
	case ')':
		l.pos++
		return sexprToken{kind: tokRParenS, leading: leading}, nil
	case '"':
		start := l.pos
		l.pos++
		closed := false
		for l.pos < len(l.src) {
			switch l.src[l.pos] {
			case '\\':
				if l.pos+1 < len(l.src) {
					l.pos += 2
					continue
				}
				l.pos++
			case '"':
				l.pos++
				closed = true
			default:
				l.pos++
				continue
			}
			break
		}
		if !closed {
			return sexprToken{}, fmt.Errorf("footprintlib: unterminated quoted atom at offset %d", start)
		}
		return sexprToken{kind: tokAtomS, raw: l.src[start:l.pos], leading: leading}, nil
	default:
		start := l.pos
		for l.pos < len(l.src) && !isSexprSpace(l.src[l.pos]) && l.src[l.pos] != '(' && l.src[l.pos] != ')' {
			l.pos++
		}
		return sexprToken{kind: tokAtomS, raw: l.src[start:l.pos], leading: leading}, nil
	}
}

func isSexprSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

type sexprParser struct {
	lex *sexprLexer
	tok sexprToken
}

func (p *sexprParser) advance() error {
	t, err := p.lex.next()
	if err != nil {
		return err
	}
	p.tok = t
	return nil
}

func (p *sexprParser) parseValue(depth int) (*kicad.Node, error) {
	switch p.tok.kind {
	case tokAtomS:
		n := &kicad.Node{Kind: kicad.KindAtom, Raw: p.tok.raw, Leading: p.tok.leading}
		if err := p.advance(); err != nil {
			return nil, err
		}
		return n, nil
	case tokLParenS:
		return p.parseList(depth)
	default:
		return nil, fmt.Errorf("footprintlib: unexpected token inside list")
	}
}

func (p *sexprParser) parseList(depth int) (*kicad.Node, error) {
	if depth > maxSexprDepth {
		return nil, fmt.Errorf("footprintlib: max nesting depth %d exceeded", maxSexprDepth)
	}

	n := &kicad.Node{Kind: kicad.KindList, Leading: p.tok.leading}
	if err := p.advance(); err != nil { // consume "("
		return nil, err
	}

	for {
		switch p.tok.kind {
		case tokRParenS:
			n.Trailing = p.tok.leading
			if err := p.advance(); err != nil { // consume ")"
				return nil, err
			}
			return n, nil
		case tokEOFS:
			return nil, fmt.Errorf("footprintlib: unexpected end of input inside list")
		default:
			child, err := p.parseValue(depth + 1)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
	}
}
