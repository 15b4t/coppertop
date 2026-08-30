package schsession

import "errors"

var (
	// ErrUnknownTarget maps to NACK{reason: "unknown_target"} at the ws layer.
	ErrUnknownTarget = errors.New("schsession: unknown target uuid")
	// ErrNothingToUndo maps to NACK{reason: "invalid_params"}.
	ErrNothingToUndo = errors.New("schsession: nothing to undo")
	// ErrNothingToRedo maps to NACK{reason: "invalid_params"}.
	ErrNothingToRedo = errors.New("schsession: nothing to redo")
	// ErrUnknownSymbol maps to NACK{reason: "invalid_params"}: the requested
	// symbol_id doesn't name anything in the hosted library (R-LIB-9 -- a
	// missing symbol is a visible, non-destructive rejection, never a
	// silent substitution).
	ErrUnknownSymbol = errors.New("schsession: symbol id not found in library")

	errSymbolMissingAt = errors.New("schsession: symbol instance has no (at ...) node with x/y")
)
