// Package overlayspike is throwaway, honest measurement scaffolding for the
// Track 1 formatting-determinism spike (tmp/planning/
// architecture_and_ai_feature_build_checklist.md Track 1; docs/architecture.md
// Part IX). It exists only to produce a real, corpus-checked answer to one
// question: can an overlay applied over an immutable base tree be serialized
// order-independently (Criterion 1) while staying textually indistinguishable
// from real KiCad output (Criterion 2)? It is NOT a production package --
// nothing in the shipped backend imports it, and it is safe to delete once
// docs/history/spikes/track1_overlay_formatting_spike.md is written and reviewed.
//
// Track 4, if it proceeds, promotes this prototype's *shape* (not this exact
// code) into internal/overlay. In particular this package deliberately does
// not answer Part III §3.3's "does every mutable node kind have a stable
// identity" corpus question -- it only exercises the UUID form NodeIdentity
// already covers, on the identified top-level kinds internal/kicad's own
// BuildFullIndex already indexes (footprint/segment/via/zone/gr_line/gr_text).
package overlayspike

import (
	"sort"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// Base wraps an immutable parsed document. Nothing in this package ever
// calls a mutating method on it (SetChildren/AppendChild/SetRaw/SetLeading/
// etc.) -- Serialize only ever calls Base.Root's read-only accessors
// (Children, Leading, Raw, Trailing, Kind, Head) plus kicad.NodeIdentity.
type Base struct {
	Root kicad.Node
}

// NodeIdentity identifies an existing node by its real (uuid ...)/
// (tstamp ...) value (kicad.NodeIdentity's covered kinds), or is the
// RootIdentity sentinel meaning "the document root itself" as a patch/
// create target. RootIdentity is deliberately NOT the empty string: a node
// with no identity at all (e.g. an ordinary (at X Y) value-list) also
// reports "" from kicad.NodeIdentity, and colliding the two would make
// every un-identified node in the tree an accidental match for a
// root-targeted patch or create.
type NodeIdentity string

// RootIdentity is the sentinel FieldPatch.Target/CreatedSubtree.Parent value
// meaning "the document root", never a real (uuid ...)/(tstamp ...) value.
const RootIdentity NodeIdentity = "\x00root"

// FieldPatch overwrites one existing numeric argument of an existing,
// identified node's single-value child list -- e.g. a footprint's
// (at X Y) position, addressed as {Target: footprintUUID, Head: "at",
// ArgIndex: 0} for X, ArgIndex: 1 for Y. Only the targeted argument's text
// changes; everything else about the child list (its own Leading, the other
// arguments, the head atom) is reproduced byte-for-byte from Base.
type FieldPatch struct {
	Target   NodeIdentity
	Head     string
	ArgIndex int
	Value    float64
}

// Tombstone marks an existing, identified node as deleted: it and its whole
// subtree are omitted from Serialize's output.
type Tombstone struct {
	Target NodeIdentity
}

// CreatedSubtree inserts a brand-new node as the last child of Parent.
// Always end-appended, never spliced into a specific position among Base's
// real children -- Part III §3.5 establishes top-level order isn't
// semantically meaningful to KiCad, so append-to-end is sufficient and this
// spike doesn't need arbitrary-position insertion machinery.
// SequencePosition is the sort key used to order CreatedSubtrees that share
// one Parent, deterministically, regardless of what order the Overlays that
// produced them are merged in -- this, not node content, is what Criterion 1
// actually needs to hold under concurrent creation.
type CreatedSubtree struct {
	Parent           NodeIdentity
	SequencePosition string
	// Build returns a freshly built, unattached subtree in its own scratch
	// *kicad.Document (kicad.NewDocument()) -- never in Base's own document,
	// so Serialize never allocates into Base at all; Base really is only
	// ever read.
	Build func() kicad.Node
}

// Overlay is one actor's independently-authored set of pending edits over a
// shared Base. Serialize accepts any number of Overlays and must produce
// identical bytes regardless of the order they're passed in, or the order
// their own Patches/Deletes/Creates slices are built in -- that's Criterion 1.
type Overlay struct {
	Patches []FieldPatch
	Deletes []Tombstone
	Creates []CreatedSubtree
}

// Serialize merges every overlay's entries over base and writes the result.
func Serialize(base Base, overlays ...Overlay) string {
	c := newCtx(base, overlays)
	var sb strings.Builder
	c.writeNode(&sb, base.Root, 0)
	sb.WriteString(base.Root.Doc().Trailing())
	return sb.String()
}

type ctx struct {
	root       kicad.Node
	deleted    map[NodeIdentity]bool
	patchesFor map[NodeIdentity][]FieldPatch
	createsFor map[NodeIdentity][]CreatedSubtree
	unit       string // Base's own real depth-1 indentation, sniffed once from Base itself
}

func newCtx(base Base, overlays []Overlay) *ctx {
	c := &ctx{
		root:       base.Root,
		deleted:    map[NodeIdentity]bool{},
		patchesFor: map[NodeIdentity][]FieldPatch{},
		createsFor: map[NodeIdentity][]CreatedSubtree{},
		unit:       detectIndentUnit(base),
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

// detectIndentUnit reads Base's own real last top-level child's Leading --
// e.g. "\n\t" or "\n  " -- rather than hardcoding either convention.
//
// This single mechanism is load-bearing for Criterion 2 across the whole
// corpus, not a simplification: a direct grep of every board in
// backend/testdata/boards/ found indentation is NOT a universal constant --
// every 20221018-family board (KiCad 6/7-era) indents 2 spaces per depth
// level, while every 20240108-and-newer board (KiCad 8.0 through 10.0)
// indents one tab per depth level, with zero exceptions across all 29 corpus
// boards checked (both families confirmed to indent depth 2 -- e.g. a zone's
// (filled_polygon) or a footprint's (pad) -- at exactly 2x the depth-1 unit,
// also with zero exceptions). A single hardcoded rule (as Track 1's own
// checklist entry originally proposed) would be indistinguishable from real
// KiCad output for only one of these two families and would read as
// machine-generated on the other.
//
// Reading it from a *real Base child* (never from another just-created,
// overlay-only sibling) is what makes this order-independent under
// concurrent creation: internal/kicad/create.go's own AppendTopLevel copies
// from "the current last child" too, and that is safe today only because
// nothing concurrent can be creating that sibling out from under a
// single-writer session. An overlay model has no such guarantee -- two
// actors' CreatedSubtrees must never depend on each other's presence or
// absence to determine formatting -- which is exactly why this rule reads
// from Base, and only Base.
func detectIndentUnit(base Base) string {
	last := base.Root.LastChild()
	if last.IsNil() {
		return "  " // no real children to sniff from; arbitrary, never hit by the corpus
	}
	return strings.TrimPrefix(last.Leading(), "\n")
}

func (c *ctx) indent(depth int) string {
	return "\n" + strings.Repeat(c.unit, depth)
}

func (c *ctx) identityOf(n kicad.Node) NodeIdentity {
	if n == c.root {
		return RootIdentity
	}
	return NodeIdentity(kicad.NodeIdentity(n))
}

func (c *ctx) writeNode(sb *strings.Builder, n kicad.Node, depth int) {
	sb.WriteString(n.Leading())
	if n.Kind() == kicad.KindAtom {
		sb.WriteString(n.Raw())
		return
	}
	sb.WriteString("(")
	id := c.identityOf(n)
	patches := c.patchesFor[id]
	for child := range n.Children() {
		if cid := c.identityOf(child); cid != "" && c.deleted[cid] {
			continue
		}
		if child.Kind() == kicad.KindList && hasPatchForHead(patches, child.Head()) {
			c.writePatchedValueList(sb, child, patches)
			continue
		}
		c.writeNode(sb, child, depth+1)
	}
	for _, cr := range c.createsFor[id] {
		sb.WriteString(c.indent(depth + 1))
		writeVerbatim(sb, cr.Build(), true)
	}
	sb.WriteString(n.Trailing())
	sb.WriteString(")")
}

func hasPatchForHead(patches []FieldPatch, head string) bool {
	for _, p := range patches {
		if p.Head == head {
			return true
		}
	}
	return false
}

// writePatchedValueList writes n (a single-value child list like (at X Y) or
// (width W)) with one or more of its arguments substituted by a FieldPatch,
// preserving n's own Leading/Trailing and every untouched argument's exact
// bytes (Leading included) -- only the targeted argument's Raw text changes,
// via kicad.FormatNumber, the same rule internal/kicad's own patch path uses.
func (c *ctx) writePatchedValueList(sb *strings.Builder, n kicad.Node, patches []FieldPatch) {
	sb.WriteString(n.Leading())
	sb.WriteString("(")
	argIndex := -1 // the head atom itself is not an argument
	for child := range n.Children() {
		sb.WriteString(child.Leading())
		if argIndex >= 0 {
			if v, ok := findPatch(patches, n.Head(), argIndex); ok {
				sb.WriteString(kicad.FormatNumber(v))
				argIndex++
				continue
			}
		}
		sb.WriteString(child.Raw())
		argIndex++
	}
	sb.WriteString(n.Trailing())
	sb.WriteString(")")
}

func findPatch(patches []FieldPatch, head string, argIndex int) (float64, bool) {
	for _, p := range patches {
		if p.Head == head && p.ArgIndex == argIndex {
			return p.Value, true
		}
	}
	return 0, false
}

// writeVerbatim writes n exactly as its own scratch document already built
// it. Constructors like kicad.Document.NewVia/NewGraphic already produce
// real-KiCad-indistinguishable formatting (space-separated inline
// arguments, kicad.FormatNumber's number convention) for everything below
// the node's own top level -- this package reuses them rather than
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
