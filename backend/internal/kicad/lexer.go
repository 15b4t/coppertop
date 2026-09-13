package kicad

import "fmt"

type tokenKind uint8

const (
	tokInvalid tokenKind = iota // the zero value: never a real token
	tokLParen
	tokRParen
	tokAtom
	tokEOF
)

// token is one lexical unit, held as offsets into the source rather than as
// strings: the parser copies these straight into a nodeRec, so the lexer
// never materializes a string and the tree never copies a byte of source.
//
// leadStart..leadEnd is the exact whitespace between the end of the previous
// token and the start of this one; it is attached to the Node built from this
// token so the original formatting round-trips without being reconstructed.
// start..end is the token's own text, meaningful for tokAtom only.
//
// tokInvalid is first in the kind list so that the zero token -- what the
// error paths below return -- cannot be mistaken for a real "(" by a caller
// that reads the value without checking the error first.
type token struct {
	kind               tokenKind
	leadStart, leadEnd uint32
	start, end         uint32
}

// maxTokens bounds adversarial input, per
// docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening".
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
	// Snapshot the leading span now: l.pos advances past the token below, so
	// reading it later would let Leading swallow the token's own text.
	leadingEnd := l.pos
	lead := func(t token) token {
		t.leadStart, t.leadEnd = uint32(leadingStart), uint32(leadingEnd)
		return t
	}

	if l.pos >= len(l.src) {
		return lead(token{kind: tokEOF}), nil
	}

	l.tokens++
	if l.tokens > maxTokens {
		return token{}, fmt.Errorf("kicad: token limit exceeded (%d)", maxTokens)
	}

	switch c := l.src[l.pos]; c {
	case '(':
		l.pos++
		return lead(token{kind: tokLParen}), nil
	case ')':
		l.pos++
		return lead(token{kind: tokRParen}), nil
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
		return lead(token{kind: tokAtom, start: uint32(start), end: uint32(l.pos)}), nil
	default:
		start := l.pos
		for l.pos < len(l.src) && !isSpace(l.src[l.pos]) && l.src[l.pos] != '(' && l.src[l.pos] != ')' {
			l.pos++
		}
		return lead(token{kind: tokAtom, start: uint32(start), end: uint32(l.pos)}), nil
	}
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}
