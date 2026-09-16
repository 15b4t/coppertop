package session

import "errors"

var (
	// ErrUnknownTarget maps to NACK{reason: "unknown_target"} at the ws layer.
	ErrUnknownTarget = errors.New("session: unknown target uuid")
	// ErrLocked maps to NACK{reason: "locked"} at the ws layer.
	ErrLocked = errors.New("session: footprint is locked")
	// ErrNothingToUndo maps to NACK{reason: "invalid_params"}.
	ErrNothingToUndo = errors.New("session: nothing to undo")
	// ErrNothingToRedo maps to NACK{reason: "invalid_params"}.
	ErrNothingToRedo = errors.New("session: nothing to redo")
	// ErrUnknownFootprint maps to NACK{reason: "invalid_params"}: the
	// requested footprint_id doesn't name anything in the hosted library
	// (R-LIB-4 -- a missing footprint is a visible, non-destructive
	// rejection, never a silent substitution).
	ErrUnknownFootprint = errors.New("session: footprint id not found in library")
	// ErrUnsupportedLayer maps to NACK{reason: "invalid_params"}: this
	// platform's first CREATE_FOOTPRINT cut only places on F.Cu -- back-side
	// placement needs the same mirror transform Phase 1's FLIP_COMPONENT
	// already implements, deliberately not duplicated
	// here for a not-yet-existing object; a follow-up can apply kicad.Flip
	// to a freshly created front-side footprint instead of guessing a
	// from-scratch back-side layout.
	ErrUnsupportedLayer = errors.New("session: create_footprint only supports F.Cu placement today")

	// ErrInvalidZoneOutline maps to NACK{reason: "invalid_params"}: a zone
	// outline needs at least 3 points to be a real polygon.
	ErrInvalidZoneOutline = errors.New("session: zone outline needs at least 3 points")

	// ErrNotAFootprint maps to NACK{reason: "invalid_params"}: SET_LOCKED
	// only targets a footprint -- unlike EDIT_OBJECT/DELETE_OBJECT, which
	// are generic over several node kinds, there is no such thing as a
	// locked segment/via/zone/graphic/text in this project's own model.
	ErrNotAFootprint = errors.New("session: target is not a footprint")

	errFootprintMissingAt = errors.New("session: footprint has no (at ...) node with x/y")
)
