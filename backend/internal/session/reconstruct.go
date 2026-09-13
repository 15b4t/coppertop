package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// SHA256Hex is the hex-digest convention already used by SaveResult's own
// SHA256Hex field, exported here so reconstruction call sites (verifying a
// replayed result against a recorded revision's sha256 -- see
// docs/architecture/storage-and-revisions.md)
// don't each reimplement it.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Reconstruct rebuilds the exact serialized bytes of a project as of a past
// doc_version (see docs/architecture/storage-and-revisions.md's
// event-sourced revision reconstruction):
// parse source, seed the session's DocVersion at baseDocVersion, replay
// entries (the caller is responsible for having already filtered/ordered
// these to start strictly after baseDocVersion and end at the target
// doc_version -- see store.CommandLog.FetchBetween), then serialize. The
// caller is responsible for verifying the result's sha256 against the
// recorded revision afterward (Δ2 step 4: "re-verify against the recorded
// sha256 before serving") -- this function only reproduces the bytes, it
// doesn't know what they're expected to hash to.
//
// baseDocVersion is 0 when source is the project's original upload (the
// traditional "replay everything from scratch" path) and non-zero when
// source is instead a retained checkpoint's own blob (ISS-03's
// reconstructRevision base-switch, cmd/server/handlers.go): New always
// starts a fresh Session's DocVersion at its Go zero value, so without this
// parameter a replay based on a non-zero-doc_version checkpoint would return
// a DocVersion short by exactly baseDocVersion, failing the caller's
// "reconstructed doc_version matches recorded" check even though the
// document content itself replayed correctly.
func Reconstruct(ctx context.Context, source []byte, baseDocVersion uint64, entries []ReplayEntry) (serialized string, docVersion uint64, err error) {
	doc, err := kicad.ParseAsPCB(ctx, string(source))
	if err != nil {
		return "", 0, fmt.Errorf("session: reconstruct: parsing source: %w", err)
	}
	sess := New("reconstruct", "", doc)
	sess.DocVersion = baseDocVersion
	if err := Replay(sess, entries); err != nil {
		return "", 0, fmt.Errorf("session: reconstruct: replay: %w", err)
	}
	return kicad.Serialize(sess.Doc), sess.DocVersion, nil
}
