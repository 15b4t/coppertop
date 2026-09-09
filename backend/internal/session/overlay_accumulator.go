package session

import (
	"fmt"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// patchKey identifies one addressable field: a target node plus the path
// (joined, since Go maps can't key on a slice) and argument index
// overlay.FieldPatch itself uses to address it.
type patchKey struct {
	target   overlay.NodeIdentity
	path     string
	argIndex int
}

func keyFor(target overlay.NodeIdentity, path []string, argIndex int) patchKey {
	return patchKey{target: target, path: strings.Join(path, "\x1f"), argIndex: argIndex}
}

// pendingCreate wraps a CreatedSubtree with a removed flag rather than
// deleting the map entry outright when the node it represents gets
// deleted. This matters for exactly one reason, found via this package's
// own corpus property test, not anticipated up front: SequencePosition
// must survive a delete-then-undo (or undo-then-redo of that delete) cycle
// unchanged. Discarding the entry on delete and minting a FRESH
// SequencePosition when it reappears sorts the restored node into the
// wrong position relative to sibling CreatedSubtrees created in the
// meantime -- a real, observed ordering divergence from live state, not a
// hypothetical.
type pendingCreate struct {
	entry   overlay.CreatedSubtree
	removed bool
}

// overlayAccumulator is Session's own staging area for dual-write entries.
// It exists because overlay.Overlay's own slices can't be efficiently
// updated or searched in place, and -- more importantly -- overlay.Serialize
// does NOT implement last-writer-wins itself: serialize.go's
// findPatchValue returns the FIRST matching FieldPatch for a given
// (Target, Path, ArgIndex), not the last, despite docs/architecture.md Part
// III's table describing that semantic. This accumulator is what actually
// guarantees at most one entry per field exists at a time, via map upsert,
// so overlay.Serialize's real behavior never has more than one candidate to
// choose from in the first place. It similarly guarantees the OTHER gap
// serialize.go's own comment discloses -- a Tombstone for an identity that's
// also a pending CreatedSubtree is not suppressed by Serialize -- never
// arises, by marking the CreatedSubtree removed (excluded from snapshot)
// rather than adding a Tombstone next to it.
type overlayAccumulator struct {
	patches map[patchKey]overlay.FieldPatch
	creates map[overlay.NodeIdentity]*pendingCreate
	deletes map[overlay.NodeIdentity]bool
	nextSeq uint64
}

func newOverlayAccumulator() *overlayAccumulator {
	return &overlayAccumulator{
		patches: map[patchKey]overlay.FieldPatch{},
		creates: map[overlay.NodeIdentity]*pendingCreate{},
		deletes: map[overlay.NodeIdentity]bool{},
	}
}

// isPendingCreate reports whether target is a node this accumulator
// currently represents as a visible (not removed) CreatedSubtree, not yet
// cleared by a rebase. Callers use this to skip field-patch bookkeeping
// entirely for such nodes: CreatedSubtree.Build re-copies the live node
// fresh on every overlay.Serialize call (see recordAppear), so any live
// edit to a pending create is already reflected without a redundant, and
// for some edit shapes unrepresentable, FieldPatch.
func (a *overlayAccumulator) isPendingCreate(target overlay.NodeIdentity) bool {
	pc, ok := a.creates[target]
	return ok && !pc.removed
}

// recordPatch upserts one field's current value. True last-writer-wins: a
// second call with the same (target, path, argIndex) overwrites the map
// entry in place rather than appending a second, shadowed one.
func (a *overlayAccumulator) recordPatch(target overlay.NodeIdentity, path []string, argIndex int, value string) {
	a.patches[keyFor(target, path, argIndex)] = overlay.FieldPatch{
		Target: target, Path: path, ArgIndex: argIndex, Value: value,
	}
}

// recordAppear records that a node now exists at identity -- either because
// it was just created (CREATE_*), or because an earlier delete of it was
// just undone. If identity was tombstoned, un-tombstoning it (removing the
// Tombstone) is sufficient on its own: overlay.Tombstone's own doc comment
// establishes that a base node reappears at its exact original position for
// free once its Tombstone is gone, since Base itself is never restructured.
// Otherwise this is a genuinely new node, recorded as a CreatedSubtree whose
// Build closure copies node into a fresh scratch document on demand
// (kicad.Document.CopyFrom, the same primitive already used for
// cross-document footprint-library instantiation) -- never re-invoking a
// NewSegment/NewVia/etc. constructor a second time, which would risk the
// two call sites silently drifting apart.
func (a *overlayAccumulator) recordAppear(identity overlay.NodeIdentity, node kicad.Node) {
	if a.deletes[identity] {
		delete(a.deletes, identity)
		return
	}
	if pc, ok := a.creates[identity]; ok {
		// Restoring a previously-removed pending create (see pendingCreate's
		// doc comment): reuse its existing SequencePosition, only refresh
		// Build so it copies the node's current (possibly further-edited)
		// content.
		pc.removed = false
		pc.entry.Build = func() kicad.Node {
			scratch := kicad.NewDocument()
			return scratch.CopyFrom(node)
		}
		return
	}
	a.nextSeq++
	seq := a.nextSeq
	a.creates[identity] = &pendingCreate{entry: overlay.CreatedSubtree{
		Parent:           overlay.RootIdentity,
		SequencePosition: fmt.Sprintf("%020d", seq),
		Build: func() kicad.Node {
			scratch := kicad.NewDocument()
			return scratch.CopyFrom(node)
		},
	}}
}

// recordDisappear records that the node at identity no longer exists --
// either a real DELETE_OBJECT, or an undo of the CREATE_* that produced it.
// If identity is a pending create, it's marked removed rather than deleted
// from the map or tombstoned: overlay.Serialize's own documented gap is
// that a Tombstone for an identity also present in Creates does NOT
// suppress the create (serialize.go's own comment: "a CreatedSubtree whose
// identity also appears in Deletes is still written"), so adding a
// Tombstone here would silently fail to delete anything -- and discarding
// the entry outright would lose its SequencePosition, which a later
// recordAppear (undo of this delete) needs back unchanged (see
// pendingCreate's doc comment). Otherwise this is a real Base node, so a
// genuine Tombstone is recorded.
func (a *overlayAccumulator) recordDisappear(identity overlay.NodeIdentity) {
	if pc, ok := a.creates[identity]; ok {
		pc.removed = true
		return
	}
	a.deletes[identity] = true
}

// snapshot flattens the accumulator's maps into a plain overlay.Overlay,
// the shape overlay.Serialize actually accepts. Called on demand
// (Session.OverlaySnapshot), not kept as the accumulator's own live
// representation, since the maps are what make upsert/removal efficient.
// Removed pending creates are excluded -- they're kept in the map only to
// preserve SequencePosition across a possible future undo, never surfaced
// while removed.
func (a *overlayAccumulator) snapshot() overlay.Overlay {
	ov := overlay.Overlay{
		Patches: make([]overlay.FieldPatch, 0, len(a.patches)),
		Deletes: make([]overlay.Tombstone, 0, len(a.deletes)),
		Creates: make([]overlay.CreatedSubtree, 0, len(a.creates)),
	}
	for _, p := range a.patches {
		ov.Patches = append(ov.Patches, p)
	}
	for id := range a.deletes {
		ov.Deletes = append(ov.Deletes, overlay.Tombstone{Target: id})
	}
	for _, pc := range a.creates {
		if !pc.removed {
			ov.Creates = append(ov.Creates, pc.entry)
		}
	}
	return ov
}
