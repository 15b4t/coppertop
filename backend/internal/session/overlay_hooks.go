package session

import (
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// atPath is the Path overlay.FieldPatch uses to address a footprint's own
// (at ...) node: "at" is a distinct child list of the footprint (Target),
// not the footprint's own direct value -- the same shape editFieldsCommand
// already uses for e.g. a segment's (width W) via Path: []string{"width"}.
var atPath = []string{"at"}

// recordFieldOverlayLocked is the dual-write hook for every mutation that
// edits an EXISTING node's field(s): Apply (MOVE/ROTATE/FLIP),
// applyEntryLocked's non-structural branch (their undo/redo), and
// EditObject. It is called after cmd.Apply has already succeeded and
// mutated node live, with result being whatever inverse Command that Apply
// call returned -- every one of restorePositionCommand/restoreRotateCommand/
// restoreFlipCommand/restoreFieldsCommand is returned identically by both
// the forward command and by itself (command.go, edit.go), so a single type
// switch here covers forward, undo, and redo uniformly with no changes to
// either file. Must be called with s.mu already held.
func (s *Session) recordFieldOverlayLocked(node kicad.Node, result Command) {
	identity := identityOf(node)
	if s.acc.isPendingCreate(identity) {
		// A pending create's Build closure re-copies the live node fresh on
		// every overlay.Serialize call -- any edit to a not-yet-rebased
		// create is already reflected for free, and recording a FieldPatch
		// on top would be redundant at best. It would also be actively
		// wrong for FLIP (below): a flip on a freshly created footprint has
		// no Base copy to patch against at all.
		return
	}
	if s.baseSnap.isAmbiguous(identity) {
		// A real, confirmed-in-the-wild case (see baseSnapshot's own doc
		// comment): more than one node in Base shares this identity string.
		// s.Index[identity] happens to reference a SPECIFIC one of them
		// (unambiguous at the arena/pointer level, which is why the live
		// mutation above already applied correctly), but a FieldPatch keyed
		// on the identity STRING would apply to every node sharing it once
		// Serialize walks Base -- not just the one actually mutated. A
		// rebase sidesteps this entirely: it captures the live document's
		// current, already-correct content via CopyFrom, which never needs
		// identity to be unique.
		s.rebaseOverlayLocked()
		return
	}
	switch r := result.(type) {
	case restorePositionCommand:
		at := node.Child("at")
		s.acc.recordPatch(identity, atPath, 1, at.ChildAt(1).Raw())
		s.acc.recordPatch(identity, atPath, 2, at.ChildAt(2).Raw())
	case restoreRotateCommand:
		// kicad.Rotate rewrites the footprint's own angle plus every pad's
		// and text's absolute angle -- the same "arbitrary number of
		// same-named siblings" situation as FLIP below, so it gets the same
		// rebase.
		s.rebaseOverlayLocked()
	case restoreFlipCommand:
		// kicad.Flip touches an arbitrary number of same-named sibling
		// nodes (every pad's/graphic's own at/layers/points) across the
		// footprint's subtree. overlay.FieldPatch.Path addresses a node the
		// same way kicad.DescendPath does, via Node.Child(head), which only
		// ever reaches the FIRST child of a given name (node.go's Child) --
		// there is no way to address "the 2nd pad's y" this way. A full
		// local rebase is the correct, if not free, way to keep fidelity
		// exact; the alternative (a per-head occurrence index in Path) is a
		// change to the overlay package itself, out of scope here.
		s.rebaseOverlayLocked()
	case restoreFieldsCommand:
		if r.text != nil {
			// gr_text's own text argument is a direct atom child of Target,
			// not nested inside a named child list the way every other
			// EDIT_OBJECT field is (width, size, drill, stroke.width,
			// effects.font.size, connect_pads.clearance). Verified directly:
			// overlay.Serialize's writeNode only ever applies a FieldPatch
			// to a child reached by descending through Path into a matched,
			// named KindList child -- a Path-less patch against a direct
			// KindAtom child is silently never applied at all (confirmed by
			// a standalone test against the real overlay package before
			// writing this comment). Same treatment as FLIP below: rebase
			// rather than record a patch that would never actually apply.
			// A rebase here also captures any height/thickness fieldValue
			// edits from the same EditObject call for free, so there's
			// nothing left to do once it runs.
			s.rebaseOverlayLocked()
			return
		}
		for _, f := range r.fields {
			target, err := kicad.DescendPath(node, f.path)
			if err != nil || target.NumChildren() <= f.argIndex {
				continue
			}
			s.acc.recordPatch(identity, f.path, f.argIndex, target.ChildAt(f.argIndex).Raw())
		}
	}
}

// recordDisappearLocked is the dual-write hook for every mutation that
// removes an existing node from the live document: DeleteObject, and
// applyStructuralLocked's "node is now gone" branch (undo-of-create,
// redo-of-delete). Must be called AFTER the live kicad.RemoveChild has
// already run, node still being the just-removed kicad.Node value (its
// content is still readable; it's simply no longer reachable from
// s.Doc.Root()).
func (s *Session) recordDisappearLocked(node kicad.Node) {
	identity := identityOf(node)
	if !s.acc.isPendingCreate(identity) && s.baseSnap.isAmbiguous(identity) {
		// Same ambiguous-identity case as recordFieldOverlayLocked, and the
		// same fix: rebase rather than record a Tombstone keyed on a
		// non-unique identity string. Because kicad.RemoveChild has already
		// run against the live document by the time every caller reaches
		// this point, rebasing HERE captures the correct post-deletion
		// state directly -- no Tombstone is even needed for this node,
		// since the freshly rebased Base simply won't contain it.
		s.rebaseOverlayLocked()
		return
	}
	s.acc.recordDisappear(identity)
}

// recordAppearLocked is the dual-write hook for every mutation that makes a
// node newly reachable in the live document: every CREATE_* command, and
// applyStructuralLocked's "node now exists" branch (undo-of-delete,
// redo-of-create).
//
// A fresh CREATE_* always assigns a brand-new identity (never reused from
// an existing node), so it's never ambiguous -- but an undo-of-delete for
// a node whose ORIGINAL delete went through recordDisappearLocked's
// ambiguous-identity rebase path is a real, different case: that delete
// recorded no Tombstone at all ("no Tombstone is even needed for this
// node, since the freshly rebased Base simply won't contain it"), so
// there is nothing in s.acc.deletes for THIS reappearance's recordAppear
// to find and clear. Without this check, overlayAccumulator.recordAppear
// falls through to its "genuinely new node" branch and records the
// reappeared node as a brand-new CreatedSubtree -- which
// overlay.CreatedSubtree always end-appends (docs/architecture.md §3.5),
// landing it at the END of the document instead of back at its real,
// original position. Found via TestDualWriteFidelityAcrossCorpus against
// blemoisture.kicad_pcb (real tstamp collisions) once
// kicad.ResolveTopLevelIdentities started giving every no-identity node
// its own addressable derived-path key -- addressable now means
// deletable-and-undoable, a path this test had never exercised for these
// nodes before. A rebase here is always safe (baseSnapshot's own doc
// comment) and captures the live document exactly as it now stands, node
// back in its correct position.
func (s *Session) recordAppearLocked(node kicad.Node) {
	identity := identityOf(node)
	if s.baseSnap.isAmbiguous(identity) {
		s.rebaseOverlayLocked()
		return
	}
	s.acc.recordAppear(identity, node)
}

// rebaseOverlayLocked collapses the current live document into a brand-new
// Base and discards the accumulated overlay -- used both by Compact (which
// already does a full-state reset for the arena-growth reason, see
// compact.go) and by the two edit shapes above that overlay.FieldPatch
// cannot express against a stale Base. Unlike Compact, this never touches
// s.Doc/s.Index/s.NetTable/undo-redo -- only the dual-write bookkeeping
// resyncs. Must be called with s.mu already held.
func (s *Session) rebaseOverlayLocked() {
	s.baseSnap = newBaseSnapshot(s.Doc)
	s.acc = newOverlayAccumulator()
}
