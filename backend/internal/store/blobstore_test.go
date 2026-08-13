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
