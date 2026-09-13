package kicad

import (
	"context"
	"fmt"
)

// MaxSourceBytes and MaxDepth are the ingest guards described in
// docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening".
//
// MaxSourceBytes was raised from 64MB to 128MB once the arena representation
// (arena.go) made a board of that size affordable to hold: at the measured
// ~2.7x resident-to-source ratio a maxed-out board costs ~345MB per open
// session, where under the previous 80-byte-per-node representation the same
// file would have cost ~1.2GB. The cap was genuinely binding on real boards,
// not hypothetically -- two real files had to be rejected at 64MB
// (jetson-agx-thor-baseboard 81MB, vme-wren 66MB); both parse and round-trip
// byte-exact under the new cap, verified directly rather than assumed.
//
// The other guards above are what still bound adversarial input, and none of
// them moved: maxTokens (50M) binds first on pathological input, since 128MB
// of nothing but "(" would be 128M tokens. MaxDepth is deliberately NOT
// scaled with this -- it is a stack-overflow guard against hostile input, not
// a capacity knob. Measured maximum nesting depth across the whole corpus is
// 6-7 against a guard of 128; raising it helps no legitimate file and only
// widens the adversarial window.
//
// Note the per-account storage quota (migrations/0002_accounts.sql, 1 GiB
// default) is the other limit a large board runs into: at this cap an account
// holds ~8 maximum-size boards before their revisions matter.
const (
	MaxSourceBytes = 128 * 1024 * 1024
	MaxDepth       = 128
)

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
	RootKiCadPCB       = "kicad_pcb"        // .kicad_pcb board file
	RootKiCadSch       = "kicad_sch"        // .kicad_sch schematic file
	RootFootprint      = "footprint"        // .kicad_mod footprint library file
	RootKiCadSymbolLib = "kicad_symbol_lib" // .kicad_sym symbol library file
	RootExport         = "export"           // kicad-cli `sch export netlist --format kicadsexpr` output
)

// ParseAs parses src into a lossless Document, enforcing the ingest guards:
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

	d := &Document{src: src, srcLen: uint32(len(src)), root: noNode}
	// Reserve the arena up front from the corpus-measured node density
	// (7.1 bytes per node on small.kicad_pcb, 9.5 on large.kicad_pcb), so a large
	// board's 5.9M nodes don't cost a chain of doubling reallocations. An
	// underestimate is harmless -- append grows it -- so the divisor is tuned to
	// the sparse end: large boards, the ones that matter, need no regrowth at all
	// and carry ~6% slack, while a dense small board pays one cheap realloc.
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
