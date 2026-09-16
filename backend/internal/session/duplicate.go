package session

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// DuplicateObjectParams is the client-facing (and replay-facing) shape for
// DUPLICATE_OBJECT.
type DuplicateObjectParams struct {
	SourceUUID string  `json:"source_uuid"`
	DX         float64 `json:"dx"`
	DY         float64 `json:"dy"`
}

// duplicatableKinds is the subset of fullyIndexedTopLevelKinds this first
// cut of DUPLICATE_OBJECT supports. zone is deliberately excluded: shifting
// a zone's position by (dx, dy) would need moving every point of its own
// outline AND its separately-computed filled_polygon geometry (potentially
// hundreds of points), a real correctness question this pass doesn't
// attempt to answer without first verifying a real zone's exact fill
// structure survives a naive point-shift -- flagged as a real, disclosed
// gap rather than guessed at.
var duplicatableKinds = map[string]bool{
	"footprint": true,
	"segment":   true,
	"via":       true,
	"gr_line":   true,
	"gr_text":   true,
}

// DuplicateObject clones an existing object (found by sourceUUID) and
// offsets the copy by (dx, dy), giving it a fresh identity distinct from
// the source's -- the source itself is never touched. No lock-check gate:
// duplicating a locked footprint is allowed (the copy is a new,
// independent, initially-unlocked object; nothing about the original
// changes).
//
// identity is the copy's own new UUID -- the live WS caller generates one
// via NewUUID() (matching CreateSegment/CreateVia's own convention);
// replay instead passes back whatever UUID was originally logged, so a
// replayed duplicate reproduces the exact same identity every time.
//
// Returns the resulting object's own CREATE_*-shaped action/params (via
// createActionAndParams, the same reporting undo-of-delete/redo-of-create
// already uses for every one of duplicatableKinds) rather than echoing
// DUPLICATE_OBJECT's own request shape back -- {source_uuid, dx, dy} tells
// a client nothing about the resulting object's actual fields (a
// segment's real start/end, a via's real size, ...), where "CREATE_TRACE"
// + real params is exactly what the client's existing
// applyPatchToLocalMeta/requestFreshBoardLoad handling for every CREATE_*
// action already knows how to apply -- no new client-side case needed for
// any of the 5 supported kinds.
func (s *Session) DuplicateObject(identity, sourceUUID string, dx, dy float64) (action string, params json.RawMessage, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.Index[sourceUUID]
	if !ok {
		return "", nil, ErrUnknownTarget
	}
	if !duplicatableKinds[src.Head()] {
		return "", nil, fmt.Errorf("session: duplicate not supported for node kind %q", src.Head())
	}

	clone := s.Doc.CopyFrom(src)
	if clone.Head() == "footprint" {
		// A footprint's own nested pads/texts each carry their own
		// identity (footprintlib.IdentityNodes) -- a byte-for-byte clone
		// would leave every one of those identical to the SOURCE
		// footprint's, a real collision the moment both instances share
		// a board. restyleSubElementIdentities (create_footprint.go)
		// already solves exactly this for CREATE_FOOTPRINT's own
		// replay-determinism needs; reused here unchanged, keyed off the
		// clone's own new top-level identity so it can never collide with
		// the source footprint's sub-elements (which are keyed off a
		// different parent identity).
		//
		// Order matters, confirmed the hard way (a real browser check
		// caught this): footprintlib.IdentityNodes walks the WHOLE
		// footprint subtree, which includes the footprint's OWN top-level
		// (uuid ...)/(tstamp ...) node, not just nested descendants (its
		// own doc comment: CREATE_FOOTPRINT only gets away with calling
		// this first because ITS footprint has no top-level identity node
		// yet at that point -- freshly instantiated from a library file,
		// per that same doc comment). A DUPLICATED footprint already has
		// one (copied from the source), so restyleSubElementIdentities
		// here would also rewrite -- and corrupt -- the top-level identity
		// to a deterministic derivative instead of leaving it alone.
		// Running overwriteTopLevelIdentity AFTER, not before, means its
		// explicit, correct assignment is always what's left standing.
		restyleSubElementIdentities(clone, identity)
		overwriteTopLevelIdentity(clone, identity)
		// CopyFrom's byte-for-byte clone would otherwise carry the
		// source's own (locked yes) straight over -- a duplicate is a
		// new, independent object, and the whole point of duplicating is
		// usually to immediately reposition the copy, which a locked
		// state would block; unlocked-by-default matches that intent
		// (the source's own lock state is completely untouched either
		// way).
		s.Doc.SetFootprintLocked(clone, false)
	} else {
		overwriteTopLevelIdentity(clone, identity)
	}
	if err := offsetPosition(clone, dx, dy); err != nil {
		return "", nil, err
	}

	kicad.AppendTopLevel(s.Doc.Root(), clone)
	s.Index[identity] = clone
	s.recordAppearLocked(clone)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: clone}})
	s.redoStack = nil
	s.DocVersion++

	action, params, err = createActionAndParams(clone, s.NetTable)
	if err != nil {
		return "", nil, err
	}
	return action, params, nil
}

// overwriteTopLevelIdentity rewrites node's own (uuid ...)/(tstamp ...)
// value in place, preserving its existing quote style -- the write-side
// counterpart to kicad.NodeIdentity's read logic (child("uuid"), else
// child("tstamp")). Used to give a freshly kicad.Document.CopyFrom'd clone
// its own distinct identity instead of the byte-for-byte copy of the
// source's identity CopyFrom otherwise leaves it with.
func overwriteTopLevelIdentity(node kicad.Node, newIdentity string) {
	idNode := node.Child("uuid")
	if idNode.IsNil() {
		idNode = node.Child("tstamp")
	}
	if idNode.IsNil() || idNode.NumChildren() < 2 {
		return
	}
	raw := newIdentity
	if isQuotedIdentityRaw(idNode.ChildAt(1).Raw()) {
		raw = `"` + newIdentity + `"`
	}
	idNode.ChildAt(1).SetRaw(raw)
}

// offsetPosition shifts node's own position field(s) by (dx, dy) -- the
// write-side counterpart to whichever *Fields reader already exists for
// that kind (internal/kicad/read.go), reusing kicad.SetNestedValue (the
// same generic nested-value setter EDIT_OBJECT already uses for width/
// size/drill/clearance) rather than a bespoke setter per kind. Only
// covers duplicatableKinds -- see that map's own doc comment for zone's
// exclusion.
func offsetPosition(node kicad.Node, dx, dy float64) error {
	switch node.Head() {
	case "footprint":
		x, y, _, err := kicad.AtPosition(node)
		if err != nil {
			return err
		}
		_, _, err = kicad.SetPosition(node, x+dx, y+dy)
		return err
	case "segment":
		startX, startY, endX, endY, _, _, _, err := kicad.SegmentFields(node, nil)
		if err != nil {
			return err
		}
		return setXY2(node, "start", startX+dx, startY+dy, "end", endX+dx, endY+dy)
	case "via":
		x, y, _, _, _, _, _, err := kicad.ViaFields(node, nil)
		if err != nil {
			return err
		}
		return setXY(node, "at", x+dx, y+dy)
	case "gr_line":
		startX, startY, endX, endY, _, _, err := kicad.GraphicFields(node)
		if err != nil {
			return err
		}
		return setXY2(node, "start", startX+dx, startY+dy, "end", endX+dx, endY+dy)
	case "gr_text":
		_, x, y, _, _, _, _, err := kicad.TextFields(node)
		if err != nil {
			return err
		}
		return setXY(node, "at", x+dx, y+dy)
	default:
		return fmt.Errorf("session: offsetPosition not supported for node kind %q", node.Head())
	}
}

// setXY sets a two-argument child list's (e.g. "at" in "(at X Y)") own X/Y
// arguments (index 1 and 2).
func setXY(node kicad.Node, field string, x, y float64) error {
	if _, err := kicad.SetNestedValue(node, []string{field}, 1, x); err != nil {
		return err
	}
	_, err := kicad.SetNestedValue(node, []string{field}, 2, y)
	return err
}

// setXY2 is setXY applied to two separate fields in one call (e.g.
// "start"/"end" on a segment/gr_line).
func setXY2(node kicad.Node, field1 string, x1, y1 float64, field2 string, x2, y2 float64) error {
	if err := setXY(node, field1, x1, y1); err != nil {
		return err
	}
	return setXY(node, field2, x2, y2)
}
