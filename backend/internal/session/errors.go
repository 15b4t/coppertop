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

	errFootprintMissingAt = errors.New("session: footprint has no (at ...) node with x/y")
)
