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
// replayed result against a recorded revision's sha256, architecture Δ2)
// don't each reimplement it.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Reconstruct rebuilds the exact serialized bytes of a project as of a past
// doc_version (architecture Δ2's event-sourced revision reconstruction):
// parse the immutable source, replay entries (the caller is responsible for
// having already filtered/ordered these to end at the target doc_version --
// see store.CommandLog.FetchUpTo), then serialize. The caller is
// responsible for verifying the result's sha256 against the recorded
// revision afterward (Δ2 step 4: "re-verify against the recorded sha256
// before serving") -- this function only reproduces the bytes, it doesn't
// know what they're expected to hash to.
func Reconstruct(ctx context.Context, source []byte, entries []ReplayEntry) (serialized string, docVersion uint64, err error) {
	doc, err := kicad.Parse(ctx, string(source))
	if err != nil {
		return "", 0, fmt.Errorf("session: reconstruct: parsing source: %w", err)
	}
	sess := New("reconstruct", "", doc)
	if err := Replay(sess, entries); err != nil {
		return "", 0, fmt.Errorf("session: reconstruct: replay: %w", err)
	}
	return kicad.Serialize(sess.Doc), sess.DocVersion, nil
}
