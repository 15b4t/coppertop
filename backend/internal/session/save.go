package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// ErrSaveVerifyFailed maps to ERROR{code: "SAVE_VERIFY_FAILED", fatal:
// false} (§6.6, §7.4 point 3).
var ErrSaveVerifyFailed = errors.New("session: save verify failed")

// SaveResult is what the caller needs to record a revisions row and reply
// SAVED (§6.6, §7.4 point 4-5).
type SaveResult struct {
	URI        string
	Bytes      int
	SHA256Hex  string
	DocVersion uint64
}

// Save implements the non-destructive save path (§7.4): serialize the
// current AST, write it via objStore under key (temp file + fsync + atomic
// rename happens inside objStore, e.g. LocalDiskStore), then read back
// exactly what was written and verify it byte-for-byte against what was
// meant to be written, and confirm it re-parses cleanly.
//
// reserve, if non-nil, is called with the serialized size in bytes after
// serialization but strictly before any write -- Phase 2's per-account
// storage-quota reservation (docs/plan/phase_02.md S2-7) hooks in here so a
// quota-exceeding save is rejected before any bytes are written, not after.
// A nil reserve skips the check entirely (Phase 1 callers, and tests that
// don't care about accounts).
//
// On verify failure, the written key is deleted and ErrSaveVerifyFailed is
// returned; the session itself is never touched by Save, so no work is
// lost either way (§7.4: "retain the session so no work is lost").
func (s *Session) Save(ctx context.Context, objStore store.ObjectStore, key string, reserve func(ctx context.Context, bytes int) error) (SaveResult, error) {
	s.mu.RLock()
	serialized := kicad.Serialize(s.Doc)
	docVersion := s.DocVersion
	s.mu.RUnlock()

	if reserve != nil {
		if err := reserve(ctx, len(serialized)); err != nil {
			return SaveResult{}, err
		}
	}

	uri, err := objStore.Put(ctx, key, strings.NewReader(serialized))
	if err != nil {
		return SaveResult{}, fmt.Errorf("session: writing revision: %w", err)
	}

	written, err := readBack(ctx, objStore, key)
	if err != nil {
		return SaveResult{}, fmt.Errorf("session: reading back revision: %w", err)
	}

	if string(written) != serialized {
		_ = objStore.Delete(ctx, key)
		return SaveResult{}, ErrSaveVerifyFailed
	}
	if _, err := kicad.Parse(ctx, string(written)); err != nil {
		_ = objStore.Delete(ctx, key)
		return SaveResult{}, ErrSaveVerifyFailed
	}

	sum := sha256.Sum256(written)
	return SaveResult{
		URI:        uri,
		Bytes:      len(written),
		SHA256Hex:  hex.EncodeToString(sum[:]),
		DocVersion: docVersion,
	}, nil
}

func readBack(ctx context.Context, objStore store.ObjectStore, key string) ([]byte, error) {
	rc, err := objStore.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}
