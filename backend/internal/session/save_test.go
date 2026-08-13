package session

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// TestT3SaveWriteVerifySucceeds is the blocking test (§6.4 T-3): a saved
// revision is re-parsed and structurally matches the in-memory AST.
func TestT3SaveWriteVerifySucceeds(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.Apply(testUUID, MoveCommand{X: 42, Y: 43}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	objStore := &store.LocalDiskStore{Root: dir}

	result, err := s.Save(context.Background(), objStore, "rev_1.kicad_pcb", nil)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if result.URI == "" {
		t.Error("URI is empty")
	}
	if result.DocVersion != s.DocVersion {
		t.Errorf("DocVersion = %d, want %d", result.DocVersion, s.DocVersion)
	}

	written, err := os.ReadFile(filepath.Join(dir, "rev_1.kicad_pcb"))
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != kicad.Serialize(s.Doc) {
		t.Error("written file does not match in-memory AST's serialization")
	}
	if result.Bytes != len(written) {
		t.Errorf("Bytes = %d, want %d", result.Bytes, len(written))
	}
}

// fakeCorruptingStore writes real bytes via an embedded LocalDiskStore but
// returns different bytes on Get, simulating a corrupted write (bit rot, a
// truncated write, a filesystem bug) so Save's verify step has something
// real to catch.
type fakeCorruptingStore struct {
	store.LocalDiskStore
	deletedKeys []string
}

func (f *fakeCorruptingStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	rc, err := f.LocalDiskStore.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	_, _ = io.ReadAll(rc) // drain, then substitute corrupted content
	return io.NopCloser(bytes.NewReader([]byte("CORRUPTED"))), nil
}

func (f *fakeCorruptingStore) Delete(ctx context.Context, key string) error {
	f.deletedKeys = append(f.deletedKeys, key)
	return f.LocalDiskStore.Delete(ctx, key)
}

func TestSaveVerifyFailureDeletesRevisionAndKeepsSession(t *testing.T) {
	s := newTestSession(t, testBoard())
	dir := t.TempDir()
	fake := &fakeCorruptingStore{LocalDiskStore: store.LocalDiskStore{Root: dir}}

	_, err := s.Save(context.Background(), fake, "rev_1.kicad_pcb", nil)
	if err != ErrSaveVerifyFailed {
		t.Fatalf("Save err = %v, want ErrSaveVerifyFailed", err)
	}
	if len(fake.deletedKeys) != 1 || fake.deletedKeys[0] != "rev_1.kicad_pcb" {
		t.Errorf("deletedKeys = %v, want [rev_1.kicad_pcb]", fake.deletedKeys)
	}

	// The session itself must be untouched: a normal Apply still works.
	if err := s.Apply(testUUID, MoveCommand{X: 1, Y: 1}); err != nil {
		t.Errorf("session unusable after failed save: %v", err)
	}
}
