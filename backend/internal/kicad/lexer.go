package kicad

import "fmt"

type tokenKind uint8

const (
	tokLParen tokenKind = iota
	tokRParen
	tokAtom
	tokEOF
)

// token is one lexical unit. leading is the exact source bytes (whitespace)
// between the end of the previous token and the start of this one; it is
// attached to the Node built from this token so the original formatting
// round-trips without being reconstructed.
type token struct {
	kind    tokenKind
	raw     string // meaningful for tokAtom only
	leading string
}

// maxTokens bounds adversarial input per §7.1.
const maxTokens = 50_000_000

// lexer tokenizes KiCad S-expression source. Quoted atoms are scanned only
// far enough to find their boundary (an unescaped closing quote); the raw
// bytes, escapes included, are kept verbatim rather than decoded, since
// nothing downstream needs the decoded value for untouched atoms.
type lexer struct {
	src    string
	pos    int
	tokens int
}

func newLexer(src string) *lexer {
	return &lexer{src: src}
}

func (l *lexer) next() (token, error) {
	leadingStart := l.pos
	for l.pos < len(l.src) && isSpace(l.src[l.pos]) {
		l.pos++
	}
	leading := l.src[leadingStart:l.pos]

	if l.pos >= len(l.src) {
		return token{kind: tokEOF, leading: leading}, nil
	}

	l.tokens++
	if l.tokens > maxTokens {
		return token{}, fmt.Errorf("kicad: token limit exceeded (%d)", maxTokens)
	}

	switch c := l.src[l.pos]; c {
	case '(':
		l.pos++
		return token{kind: tokLParen, leading: leading}, nil
	case ')':
		l.pos++
		return token{kind: tokRParen, leading: leading}, nil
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
			return token{}, fmt.Errorf("kicad: unterminated quoted atom at offset %d", start)
		}
		return token{kind: tokAtom, raw: l.src[start:l.pos], leading: leading}, nil
	default:
		start := l.pos
		for l.pos < len(l.src) && !isSpace(l.src[l.pos]) && l.src[l.pos] != '(' && l.src[l.pos] != ')' {
			l.pos++
		}
		return token{kind: tokAtom, raw: l.src[start:l.pos], leading: leading}, nil
	}
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}
