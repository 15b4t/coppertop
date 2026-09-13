package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BlobStore is content-addressed storage layered over an ObjectStore (see
// docs/architecture/storage-and-revisions.md): objects are keyed by
// sha256(content) rather than by
// caller-chosen path, and reference-counted in blob_refs so two projects --
// or two saves of the same project -- with byte-identical content share one
// stored blob instead of each being written again in full.
type BlobStore struct {
	objStore ObjectStore
	pool     *pgxpool.Pool
}

// NewBlobStore wraps objStore for storage and pool for the blob_refs
// reference-count table. It does not own either's lifecycle.
func NewBlobStore(objStore ObjectStore, pool *pgxpool.Pool) *BlobStore {
	return &BlobStore{objStore: objStore, pool: pool}
}

// BlobKey returns the ObjectStore key a blob with this sha256 hex digest is
// stored under. Exported so callers that need to record a legacy-shaped
// "uri" column (projects.source_uri, revisions.uri) alongside the hash can
// do so without BlobStore needing a separate key-returning method --
// Put/Get/Release all operate on the hash itself, which is also what a
// caller wants for verification (comparing against a recorded sha256), not
// the key.
func BlobKey(sha256Hex string) string {
	return "blobs/" + sha256Hex
}

// blobKeyPrefix is BlobKey's own prefix, factored out so ParseBlobKey can't
// drift out of sync with it.
const blobKeyPrefix = "blobs/"

// ParseBlobKey extracts the sha256 hex digest from a key produced by
// BlobKey, or reports ok=false for anything else -- notably, a legacy
// Phase-1-shaped literal key (e.g. "projects/{id}/source.kicad_pcb") from a
// project uploaded before this content-addressed scheme existed. Callers
// use this to decide whether a stored "uri" is safe to Release (has a
// blob_refs row to decrement) versus a legacy key that was never
// reference-counted and should simply be left alone.
func ParseBlobKey(key string) (sha256Hex string, ok bool) {
	if !strings.HasPrefix(key, blobKeyPrefix) {
		return "", false
	}
	hash := strings.TrimPrefix(key, blobKeyPrefix)
	if len(hash) != sha256.Size*2 {
		return "", false
	}
	return hash, true
}

// Put stores data content-addressed and increments its reference count,
// inserting a new blob_refs row at count 1 if this is the first reference.
// If a blob with this exact content already exists, no bytes are written to
// objStore at all -- only the reference count is incremented, which is
// exactly the dedup this type exists to provide. Returns the sha256 hex
// digest, the durable reference callers store (e.g. revisions.sha256) and
// pass to Get/Release later.
func (b *BlobStore) Put(ctx context.Context, data []byte) (sha256Hex string, err error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	var inserted bool
	err = b.pool.QueryRow(ctx, `
		INSERT INTO blob_refs (sha256, ref_count, bytes) VALUES ($1, 1, $2)
		ON CONFLICT (sha256) DO UPDATE SET ref_count = blob_refs.ref_count + 1
		RETURNING (xmax = 0)
	`, hash, len(data)).Scan(&inserted)
	if err != nil {
		return "", fmt.Errorf("upserting blob_refs: %w", err)
	}

	// A row already existing in blob_refs is normally enough to know the
	// bytes are already stored -- but self-heal rather than blindly trust
	// that in the one case where it can legitimately go stale: the object
	// store and blob_refs are supposed to always move together, but if
	// they ever diverge (storage restored from an older backup than the
	// DB, a manually cleared bucket, or -- the case this project's own
	// test suite actually hit -- a persistent dev database paired with
	// object storage that isn't equally persistent), a claimed blob that
	// no longer actually exists should be rewritten, not silently served
	// as "already there" until something downstream fails to read it.
	if inserted || !b.exists(ctx, hash) {
		if _, err := b.objStore.Put(ctx, BlobKey(hash), bytes.NewReader(data)); err != nil {
			b.rollbackIncrement(ctx, hash, inserted)
			return "", fmt.Errorf("writing blob: %w", err)
		}
	}
	return hash, nil
}

// rollbackIncrement undoes exactly the ref_count increment the upsert above
// performed for this call, regardless of which branch it took: if inserted,
// this call was the row's only reference, so nothing else depends on it and
// it's safe to remove entirely; otherwise the row pre-existed and only this
// call's +1 needs undoing (removing the row too if that brings it back to
// zero), since a caller elsewhere may still hold a reference to the
// original count. Without this, a self-heal rewrite that itself fails on an
// already-existing row would permanently strand ref_count one higher than
// the number of real references, leaking that blob forever (it can never
// reach zero and be garbage-collected in Release).
func (b *BlobStore) rollbackIncrement(ctx context.Context, hash string, inserted bool) {
	if inserted {
		_, _ = b.pool.Exec(ctx, `DELETE FROM blob_refs WHERE sha256 = $1`, hash)
		return
	}
	var refCount int
	err := b.pool.QueryRow(ctx, `
		UPDATE blob_refs SET ref_count = ref_count - 1 WHERE sha256 = $1
		RETURNING ref_count
	`, hash).Scan(&refCount)
	if err == nil && refCount <= 0 {
		_, _ = b.pool.Exec(ctx, `DELETE FROM blob_refs WHERE sha256 = $1`, hash)
	}
}

// exists reports whether hash's blob is actually readable from objStore,
// independent of what blob_refs claims.
func (b *BlobStore) exists(ctx context.Context, sha256Hex string) bool {
	rc, err := b.objStore.Get(ctx, BlobKey(sha256Hex))
	if err != nil {
		return false
	}
	_ = rc.Close()
	return true
}

// Get returns the full content stored under sha256Hex.
func (b *BlobStore) Get(ctx context.Context, sha256Hex string) ([]byte, error) {
	rc, err := b.objStore.Get(ctx, BlobKey(sha256Hex))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

// Release decrements sha256Hex's reference count by one. At zero, the
// underlying object is deleted and the blob_refs row removed -- garbage
// collection at zero -- so nothing accumulates storage
// forever just because it was written once.
func (b *BlobStore) Release(ctx context.Context, sha256Hex string) error {
	var refCount int
	err := b.pool.QueryRow(ctx, `
		UPDATE blob_refs SET ref_count = ref_count - 1 WHERE sha256 = $1
		RETURNING ref_count
	`, sha256Hex).Scan(&refCount)
	if err != nil {
		return fmt.Errorf("decrementing blob_refs: %w", err)
	}
	if refCount <= 0 {
		if err := b.objStore.Delete(ctx, BlobKey(sha256Hex)); err != nil {
			return fmt.Errorf("deleting garbage-collected blob: %w", err)
		}
		if _, err := b.pool.Exec(ctx, `DELETE FROM blob_refs WHERE sha256 = $1`, sha256Hex); err != nil {
			return fmt.Errorf("removing blob_refs row: %w", err)
		}
	}
	return nil
}
