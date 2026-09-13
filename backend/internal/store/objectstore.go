package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

// ObjectStore is the immutable-storage interface for source uploads and
// saved revisions (see docs/architecture/storage-and-revisions.md). The
// uploaded source is written once and never modified; each save writes a
// new revision key.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader) (uri string, err error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes key. Used to discard a revision that failed the
	// write-verify check before it's ever recorded.
	Delete(ctx context.Context, key string) error
}

// LocalDiskStore is the dev/single-node ObjectStore backed by a local
// directory. An S3-backed implementation can satisfy the same interface
// without changing callers.
type LocalDiskStore struct {
	Root string
}

// Put writes r to Root/key via temp-file + fsync + atomic rename, matching
// the non-destructive save discipline used for revisions.
func (s *LocalDiskStore) Put(_ context.Context, key string, r io.Reader) (string, error) {
	path := filepath.Join(s.Root, key)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return "file://" + path, nil
}

// Get opens key for reading; the caller must close it.
func (s *LocalDiskStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(s.Root, key))
}

// Delete removes key.
func (s *LocalDiskStore) Delete(_ context.Context, key string) error {
	return os.Remove(filepath.Join(s.Root, key))
}
