package footprintlib

import "errors"

// ErrNotFound is returned by Library.Get and Library.Instantiate when the
// requested ID doesn't name a footprint in the library. R-LIB-4 requires a
// missing footprint be a visible, non-destructive state: callers must
// check for this error explicitly and surface the gap (e.g. a placeholder
// on canvas, a clear error to the user) rather than treating a nil result
// as "nothing to do" or silently substituting a different footprint.
var ErrNotFound = errors.New("footprintlib: footprint not found")
