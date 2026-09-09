package overlay

import (
	"sort"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Serialize merges every overlay's entries over base and writes the
// result. Byte-identical regardless of the order overlays (or their own
// Patches/Deletes/Creates slices) are passed in -- Track 1's Criterion 1,
// re-verified against the full corpus by this package's own tests.
func Serialize(base Base, overlays ...Overlay) string {
	c := newCtx(base, overlays)
	var sb strings.Builder
	c.writeNode(&sb, base.Root, 0, nil, 0)
	sb.WriteString(base.Root.Doc().Trailing())
	return sb.String()
}

type ctx struct {
	root       kicad.Node
	deleted    map[NodeIdentity]bool
	patchesFor map[NodeIdentity][]FieldPatch
	createsFor map[NodeIdentity][]CreatedSubtree
	lineBreak  string // Base's own real line break ("\r\n" or "\n"), sniffed once from Base itself
	unit       string // Base's own real depth-1 indentation (line break already stripped)
}

func newCtx(base Base, overlays []Overlay) *ctx {
	lineBreak, unit := detectIndent(base)
	c := &ctx{
		root:       base.Root,
		deleted:    map[NodeIdentity]bool{},
		patchesFor: map[NodeIdentity][]FieldPatch{},
		createsFor: map[NodeIdentity][]CreatedSubtree{},
		lineBreak:  lineBreak,
		unit:       unit,
	}
	for _, o := range overlays {
		for _, p := range o.Patches {
			c.patchesFor[p.Target] = append(c.patchesFor[p.Target], p)
		}
		for _, t := range o.Deletes {
			c.deleted[t.Target] = true
		}
		for _, cr := range o.Creates {
			c.createsFor[cr.Parent] = append(c.createsFor[cr.Parent], cr)
		}
	}
	for parent, list := range c.createsFor {
		sorted := make([]CreatedSubtree, len(list))
		copy(sorted, list)
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].SequencePosition < sorted[j].SequencePosition
		})
		c.createsFor[parent] = sorted
	}
	return c
}

// detectIndent reads Base's own real last top-level child's Leading --
// e.g. "\n\t", "\n  ", or a real third-party export's "\r\n  " -- rather
// than hardcoding either indentation convention (the same corpus-verified
// mechanism internal/kicad.detectDepthUnit uses for Track 4.0's NodeShape).
// Reading it from a real Base child (never from another just-created,
// overlay-only sibling) is what makes indentation order-independent under
// concurrent creation.
//
// Returns the line break and the per-depth unit separately -- LOAD-BEARING,
// found via this package's own corpus property test (backend/internal/
// session/overlay_fidelity_test.go) against a real CRLF-formatted board
// (backend/testdata/boards/ergotravel.kicad_pcb): a bare
// strings.TrimPrefix(leading, "\n") does nothing when leading actually
// starts with "\r\n" (it doesn't start with "\n"), so unit silently ends up
// as "\r\n  " instead of "  ", and indent() then prepended its OWN
// hardcoded "\n" on top of that, producing a mixed "\n\r\n" sequence that
// matched neither line-ending convention. Splitting the line break out
// explicitly, and having indent() use exactly what was detected rather than
// hardcoding "\n", fixes both the extraction and the reconstruction sides
// of the same bug.
func detectIndent(base Base) (lineBreak, unit string) {
	last := base.Root.LastChild()
	if last.IsNil() {
		return "\n", "  " // no real children to sniff from; arbitrary, never hit by the corpus
	}
	leading := last.Leading()
	if rest, ok := strings.CutPrefix(leading, "\r\n"); ok {
		return "\r\n", rest
	}
	return "\n", strings.TrimPrefix(leading, "\n")
}

func (c *ctx) indent(depth int) string {
	return c.lineBreak + strings.Repeat(c.unit, depth)
}

func (c *ctx) identityOf(n kicad.Node) NodeIdentity {
	if n == c.root {
		return RootIdentity
	}
	return NodeIdentity(kicad.NodeIdentity(n))
}

// writeNode writes n, applying any FieldPatch in activePatches whose
// Path[level:] still needs matching against n's own descendants. level is
// how many of each active patch's Path segments have already been matched
// walking down from its Target; activePatches is empty once n is not
// (an ancestor of) any patch's remaining path, the common case.
func (c *ctx) writeNode(sb *strings.Builder, n kicad.Node, depth int, activePatches []FieldPatch, level int) {
	sb.WriteString(n.Leading())
	if n.Kind() == kicad.KindAtom {
		sb.WriteString(n.Raw())
		return
	}
	sb.WriteString("(")
	id := c.identityOf(n)
	patches, lvl := activePatches, level
	if p, ok := c.patchesFor[id]; ok {
		patches, lvl = p, 0
	}
	for child := range n.Children() {
		if cid := c.identityOf(child); cid != "" && c.deleted[cid] {
			continue
		}
		if child.Kind() == kicad.KindList {
			matched := matchingPatches(patches, lvl, child.Head())
			if len(matched) > 0 {
				terminal := terminalPatches(matched, lvl)
				if len(terminal) > 0 {
					c.writePatchedValueList(sb, child, terminal)
					continue
				}
				c.writeNode(sb, child, depth+1, matched, lvl+1)
				continue
			}
		}
		c.writeNode(sb, child, depth+1, nil, 0)
	}
	// Note: a Tombstone can only remove a node already present in Base --
	// it is never checked against createsFor here, so a CreatedSubtree
	// whose identity also appears in Deletes is still written. Tombstoning
	// a same-pass create isn't a real use case today (undoing a create
	// before it's merged just means omitting that CreatedSubtree, not
	// tombstoning it), but this is worth knowing if that ever changes.
	for _, cr := range c.createsFor[id] {
		sb.WriteString(c.indent(depth + 1))
		writeVerbatim(sb, cr.Build(), true)
	}
	sb.WriteString(n.Trailing())
	sb.WriteString(")")
}

// matchingPatches returns the patches in active whose Path[level] equals
// head -- the candidates for descending into (or terminating at) this
// child.
func matchingPatches(active []FieldPatch, level int, head string) []FieldPatch {
	var out []FieldPatch
	for _, p := range active {
		if level < len(p.Path) && p.Path[level] == head {
			out = append(out, p)
		}
	}
	return out
}

// terminalPatches returns the subset of matched whose Path is exactly
// level+1 long -- i.e. the child just matched IS the final node whose
// ChildAt(ArgIndex) gets substituted, mirroring kicad.DescendPath's own
// walk (path exhausted means "this is the target").
func terminalPatches(matched []FieldPatch, level int) []FieldPatch {
	var out []FieldPatch
	for _, p := range matched {
		if len(p.Path) == level+1 {
			out = append(out, p)
		}
	}
	return out
}

// writePatchedValueList writes n (the exact node kicad.DescendPath would
// land on for one or more FieldPatches) with the argument(s) at each
// patch's ArgIndex substituted, preserving n's own Leading/Trailing and
// every untouched argument's exact bytes (Leading included) -- only the
// targeted argument's Raw text changes, to the patch's own already-
// formatted Value.
func (c *ctx) writePatchedValueList(sb *strings.Builder, n kicad.Node, patches []FieldPatch) {
	sb.WriteString(n.Leading())
	sb.WriteString("(")
	i := 0
	for child := range n.Children() {
		sb.WriteString(child.Leading())
		if v, ok := findPatchValue(patches, i); ok {
			sb.WriteString(v)
		} else {
			sb.WriteString(child.Raw())
		}
		i++
	}
	sb.WriteString(n.Trailing())
	sb.WriteString(")")
}

func findPatchValue(patches []FieldPatch, argIndex int) (string, bool) {
	for _, p := range patches {
		if p.ArgIndex == argIndex {
			return p.Value, true
		}
	}
	return "", false
}

// writeVerbatim writes n exactly as its own scratch document already built
// it. kicad's constructors (NewVia, NewSegment, NewText, ...) already
// produce real-KiCad-indistinguishable formatting for everything below the
// node's own top level -- this package reuses them rather than
// reimplementing node-shape formatting a second time. Only the node's own
// top-level Leading is overridden by the caller (skipOwnLeading), since a
// freshly built subtree doesn't know its eventual depth in Base's tree
// until Serialize places it there.
func writeVerbatim(sb *strings.Builder, n kicad.Node, skipOwnLeading bool) {
	if !skipOwnLeading {
		sb.WriteString(n.Leading())
	}
	if n.Kind() == kicad.KindAtom {
		sb.WriteString(n.Raw())
		return
	}
	sb.WriteString("(")
	for child := range n.Children() {
		writeVerbatim(sb, child, false)
	}
	sb.WriteString(n.Trailing())
	sb.WriteString(")")
}
