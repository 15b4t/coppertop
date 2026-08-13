package store

import (
	"context"
	"testing"
)

func testRevisionStore(t *testing.T) (*RevisionStore, string) {
	t.Helper()
	pool := openTestPool(t)

	var projectID string
	err := pool.QueryRow(context.Background(), `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('revisions-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	return NewRevisionStore(pool), projectID
}

func TestRevisionInsertAndGet(t *testing.T) {
	rs, projectID := testRevisionStore(t)

	if err := rs.Insert(context.Background(), projectID, 1, "blobs/abc", 3, 42, "abc"); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	rev, found, err := rs.Get(context.Background(), projectID, 1)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found {
		t.Fatal("Get did not find the inserted revision")
	}
	if rev.URI != "blobs/abc" || rev.DocVersion != 3 || rev.Bytes != 42 || rev.SHA256Hex != "abc" {
		t.Errorf("Get = %+v, want URI=blobs/abc DocVersion=3 Bytes=42 SHA256Hex=abc", rev)
	}
}

func TestRevisionGetNotFound(t *testing.T) {
	rs, projectID := testRevisionStore(t)
	_, found, err := rs.Get(context.Background(), projectID, 999)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if found {
		t.Error("Get found a nonexistent revision")
	}
}

func TestRevisionEmptyURIStoredAsNull(t *testing.T) {
	rs, projectID := testRevisionStore(t)
	if err := rs.Insert(context.Background(), projectID, 1, "", 1, 10, "hash1"); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	rev, found, err := rs.Get(context.Background(), projectID, 1)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v", found, err)
	}
	if rev.URI != "" {
		t.Errorf("URI = %q, want empty for a non-checkpoint revision", rev.URI)
	}
}

func TestCurrentCheckpointIsMostRecentNonNullURI(t *testing.T) {
	rs, projectID := testRevisionStore(t)

	// Mirrors the real save flow: each new checkpoint clears the previous
	// one before (or as part of) being written, so at most one revision
	// ever has a non-null uri at a time.
	if err := rs.Insert(context.Background(), projectID, 1, "blobs/hash1", 1, 10, "hash1"); err != nil {
		t.Fatalf("Insert 1: %v", err)
	}
	if err := rs.ClearCheckpoint(context.Background(), projectID, 1); err != nil {
		t.Fatalf("ClearCheckpoint 1: %v", err)
	}
	if err := rs.Insert(context.Background(), projectID, 2, "blobs/hash2", 2, 12, "hash2"); err != nil {
		t.Fatalf("Insert 2: %v", err)
	}

	checkpoint, found, err := rs.CurrentCheckpoint(context.Background(), projectID)
	if err != nil {
		t.Fatalf("CurrentCheckpoint: %v", err)
	}
	if !found || checkpoint.N != 2 || checkpoint.URI != "blobs/hash2" {
		t.Errorf("CurrentCheckpoint = %+v,%v, want revision 2", checkpoint, found)
	}

	if err := rs.ClearCheckpoint(context.Background(), projectID, 2); err != nil {
		t.Fatalf("ClearCheckpoint: %v", err)
	}
	_, found, err = rs.CurrentCheckpoint(context.Background(), projectID)
	if err != nil {
		t.Fatalf("CurrentCheckpoint after clear: %v", err)
	}
	if found {
		t.Error("CurrentCheckpoint still found a checkpoint after ClearCheckpoint")
	}

	rev1, found, err := rs.Get(context.Background(), projectID, 1)
	if err != nil || !found {
		t.Fatalf("Get revision 1: found=%v err=%v", found, err)
	}
	if rev1.URI != "" {
		t.Errorf("revision 1's URI = %q, want empty (already cleared earlier)", rev1.URI)
	}
}

func TestCurrentCheckpointNoneYet(t *testing.T) {
	rs, projectID := testRevisionStore(t)
	_, found, err := rs.CurrentCheckpoint(context.Background(), projectID)
	if err != nil {
		t.Fatalf("CurrentCheckpoint: %v", err)
	}
	if found {
		t.Error("CurrentCheckpoint found one for a project with no revisions")
	}
}
