package session

import (
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// newBaseFrom builds an independent, immutable overlay.Base snapshot of
// doc's current content via kicad.Document.CopyFrom (already used for
// cross-document footprint-library instantiation, internal/kicad/
// arena.go:224) rather than a second text parse -- cheaper, and doesn't
// require keeping the original source string around.
//
// LOAD-BEARING: kicad.NewDocument returns a Document with trailStart/
// trailEnd both zero (arena.go:105-119), and CopyFrom only ever copies node
// structure -- it never touches the destination document's own trailing
// bytes. overlay.Serialize calls base.Root.Doc().Trailing() (serialize.go),
// so skipping SetTrailingBytes here would silently produce a Base whose
// Serialize output is missing the source's real trailing bytes (typically
// the final newline) -- every fidelity check would fail by exactly the tail
// bytes. Confirmed directly against arena.go before writing this.
func newBaseFrom(doc *kicad.Document) overlay.Base {
	scratch := kicad.NewDocument()
	root := scratch.CopyFrom(doc.Root())
	scratch.SetTrailingBytes(doc.Trailing())
	return overlay.Base{Root: root}
}

// identityOf mirrors overlay.NodeIdentity's own (uuid ...)/(tstamp ...)
// convention -- kicad.NodeIdentity already implements it; this just wraps
// the return type.
func identityOf(n kicad.Node) overlay.NodeIdentity {
	return overlay.NodeIdentity(kicad.NodeIdentity(n))
}

// baseSnapshot pairs an overlay.Base with an index over it (kicad.
// BuildFullIndex, the same indexer s.Index already uses), so dual-write
// hooks can cheaply ask "does Base itself have this identity, and what does
// its own copy of the node look like" -- needed for ROTATE_COMPONENT's
// append-a-third-argument case (see recordRotateOverlayLocked in
// overlay_hooks.go), where the answer determines whether the current live
// state is patchable against Base at all, or needs a rebase.
//
// ambiguous flags an identity string that is not safe to key a Tombstone
// or FieldPatch on, for either of two real, confirmed-in-the-wild reasons
// -- not a hypothetical:
//
//   - This Base's own top-level indexed nodes carry it MORE than once:
//     backend/testdata/boards/blemoisture.kicad_pcb has three separate
//     real (zone ...) nodes all sharing the literal (tstamp 0).
//   - It's empty -- the node has no native (uuid ...)/(tstamp ...) at all:
//     backend/testdata/boards/filmscanner.kicad_pcb has real footprint
//     and gr_text nodes with neither field.
//
// kicad.BuildFullIndex/kicad.ResolveTopLevelIdentities give every node in
// both cases its own derived-path key now, so identityOf (which calls
// kicad.NodeIdentity directly, the native-only value, not the
// derived-path-aware one) would otherwise be the only place in this
// package still capable of aliasing them: two different real nodes both
// reporting "" collapse to the identical overlay.NodeIdentity(""), the
// same way blemoisture's three zones used to collapse to "0". The live
// arena is still always correct despite this, because every existing
// mutation command (MOVE/ROTATE/FLIP/EditObject/DeleteObject) operates on
// the actual kicad.Node object s.Index handed it, never re-deriving
// identity to find its target. The overlay model has no such luxury:
// Base and the live s.Doc are separate Document instances correlated ONLY
// by identity string, so a Tombstone or FieldPatch keyed on an ambiguous
// identity would affect every node sharing it, not just the one actually
// mutated/deleted. See recordFieldOverlayLocked and recordDisappearLocked
// (overlay_hooks.go) for the fix: rebase instead of trusting
// identity-keyed overlay ops for these, which is always safe since a
// rebase never depends on identity at all (kicad.Document.CopyFrom copies
// the tree verbatim).
type baseSnapshot struct {
	base      overlay.Base
	index     kicad.Index
	ambiguous map[string]bool
}

func newBaseSnapshot(doc *kicad.Document) baseSnapshot {
	b := newBaseFrom(doc)
	return baseSnapshot{base: b, index: kicad.BuildFullIndex(b.Root), ambiguous: findAmbiguousIdentities(b.Root)}
}

// findAmbiguousIdentities mirrors kicad.BuildFullIndex's own top-level walk
// and kind filter, but -- unlike that function, which now gives every node
// its own derived-path key -- reports every *native* identity value
// (including the empty string) that more than one indexed-kind node
// carries, so dual-write can recognize when identityOf's raw
// kicad.NodeIdentity value is not safe to key a Tombstone/FieldPatch on.
// Empty is always reported as ambiguous the moment it occurs at all (never
// needs a second occurrence to count): every no-identity node already
// aliases to the same overlay.NodeIdentity(""), so a board with even one
// such node needs the rebase fallback for it, the same way two or more
// nodes sharing a real non-empty value do.
func findAmbiguousIdentities(root kicad.Node) map[string]bool {
	counts := map[string]int{}
	hasMissing := false
	for c := range root.Children() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "footprint", "segment", "via", "zone", "gr_line", "gr_text":
		default:
			continue
		}
		id := kicad.NodeIdentity(c)
		if id == "" {
			hasMissing = true
			continue
		}
		counts[id]++
	}
	dup := map[string]bool{}
	if hasMissing {
		dup[""] = true
	}
	for id, n := range counts {
		if n > 1 {
			dup[id] = true
		}
	}
	return dup
}

// nodeIn looks up id in this snapshot's own Base copy -- a nil Node
// (IsNil() true) if Base has no such identity (e.g. the node was created
// after this snapshot was taken).
func (b baseSnapshot) nodeIn(id overlay.NodeIdentity) kicad.Node {
	return b.index[string(id)]
}

// isAmbiguous reports whether id is not safe to address via a Tombstone or
// FieldPatch against this Base -- see the baseSnapshot doc comment.
func (b baseSnapshot) isAmbiguous(id overlay.NodeIdentity) bool {
	return b.ambiguous[string(id)]
}
