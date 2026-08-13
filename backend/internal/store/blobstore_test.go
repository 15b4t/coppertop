package store

import (
	"bytes"
	"context"
	"testing"
)

func testBlobStore(t *testing.T) *BlobStore {
	t.Helper()
	pool := openTestPool(t)
	objStore := &LocalDiskStore{Root: t.TempDir()}
	return NewBlobStore(objStore, pool)
}

func refCount(t *testing.T, b *BlobStore, hash string) (count int, exists bool) {
	t.Helper()
	err := b.pool.QueryRow(context.Background(),
		`SELECT ref_count FROM blob_refs WHERE sha256 = $1`, hash,
	).Scan(&count)
	if err != nil {
		return 0, false
	}
	return count, true
}

func TestBlobStorePutGet(t *testing.T) {
	b := testBlobStore(t)
	data := []byte("hello, content-addressed world")

	hash, err := b.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	t.Cleanup(func() { _ = b.Release(context.Background(), hash) })

	got, err := b.Get(context.Background(), hash)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("Get returned %q, want %q", got, data)
	}

	count, ok := refCount(t, b, hash)
	if !ok || count != 1 {
		t.Errorf("ref_count = %d,%v, want 1,true", count, ok)
	}
}

func TestBlobStoreDedupesIdenticalContent(t *testing.T) {
	b := testBlobStore(t)
	data := []byte("duplicate me")

	hash1, err := b.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("first Put: %v", err)
	}
	hash2, err := b.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("second Put: %v", err)
	}
	t.Cleanup(func() {
		_ = b.Release(context.Background(), hash1)
		_ = b.Release(context.Background(), hash1)
	})

	if hash1 != hash2 {
		t.Fatalf("hash1 = %q, hash2 = %q, want equal for identical content", hash1, hash2)
	}
	count, ok := refCount(t, b, hash1)
	if !ok || count != 2 {
		t.Errorf("ref_count after two Puts of identical content = %d,%v, want 2,true", count, ok)
	}
}

func TestBlobStoreReleaseGarbageCollectsAtZero(t *testing.T) {
	b := testBlobStore(t)
	data := []byte("ephemeral content")

	hash, err := b.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := b.Release(context.Background(), hash); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if _, ok := refCount(t, b, hash); ok {
		t.Error("blob_refs row still present after ref count reached zero")
	}
	if _, err := b.Get(context.Background(), hash); err == nil {
		t.Error("Get succeeded after garbage collection, want an error")
	}
}

func TestBlobStoreReleaseDecrementsWithoutDeletingWhileStillReferenced(t *testing.T) {
	b := testBlobStore(t)
	data := []byte("shared content")

	hash, err := b.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("first Put: %v", err)
	}
	if _, err := b.Put(context.Background(), data); err != nil {
		t.Fatalf("second Put: %v", err)
	}
	t.Cleanup(func() { _ = b.Release(context.Background(), hash) })

	if err := b.Release(context.Background(), hash); err != nil {
		t.Fatalf("Release: %v", err)
	}

	count, ok := refCount(t, b, hash)
	if !ok || count != 1 {
		t.Errorf("ref_count after one of two references released = %d,%v, want 1,true", count, ok)
	}
	if _, err := b.Get(context.Background(), hash); err != nil {
		t.Errorf("Get failed while still referenced: %v", err)
	}
}

// TestPutSelfHealsWhenBlobRefsRowExistsButObjectIsMissing is the real
// scenario this project's own test suite hit: a persistent blob_refs row
// (in a long-lived dev Postgres) whose underlying object no longer exists
// (a fresh, ephemeral ObjectStore -- e.g. a different test's t.TempDir(), or
// in production, storage restored from an older backup than the DB). Put
// must not trust the row alone and skip writing; it should notice the
// object is actually missing and rewrite it.
func TestPutSelfHealsWhenBlobRefsRowExistsButObjectIsMissing(t *testing.T) {
	pool := openTestPool(t)
	// Unique content per run (same reasoning as cmd/server's testBoard):
	// this test shares a persistent dev Postgres across runs, so fixed
	// content would accumulate a stale blob_refs row across independent
	// `go test` invocations and make the ref_count assertion below flaky.
	data := []byte("content whose blob_refs row outlives its object store: " + randomHex(t))

	store1 := NewBlobStore(&LocalDiskStore{Root: t.TempDir()}, pool)
	hash, err := store1.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("first Put: %v", err)
	}
	t.Cleanup(func() {
		_ = store1.Release(context.Background(), hash)
		_ = store1.Release(context.Background(), hash)
	})

	// A different ObjectStore instance (fresh root), same blob_refs row --
	// exactly the shape of "DB remembers it, storage doesn't have it."
	store2 := NewBlobStore(&LocalDiskStore{Root: t.TempDir()}, pool)
	hash2, err := store2.Put(context.Background(), data)
	if err != nil {
		t.Fatalf("second Put (different object store): %v", err)
	}
	if hash2 != hash {
		t.Fatalf("hash2 = %q, want %q (identical content)", hash2, hash)
	}

	got, err := store2.Get(context.Background(), hash)
	if err != nil {
		t.Fatalf("Get from store2 after self-healing Put: %v", err)
	}
	if string(got) != string(data) {
		t.Errorf("Get from store2 = %q, want %q", got, data)
	}

	count, ok := refCount(t, store1, hash)
	if !ok || count != 2 {
		t.Errorf("ref_count = %d,%v, want 2,true (self-heal must still increment, not skip accounting)", count, ok)
	}
}
