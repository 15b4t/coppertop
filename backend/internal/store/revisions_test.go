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

	if err := rs.Insert(context.Background(), projectID, 1, "blobs/abc", 3, 42, "abc", false, 0, nil); err != nil {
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
	if err := rs.Insert(context.Background(), projectID, 1, "", 1, 10, "hash1", false, 0, nil); err != nil {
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
	if err := rs.Insert(context.Background(), projectID, 1, "blobs/hash1", 1, 10, "hash1", false, 0, nil); err != nil {
		t.Fatalf("Insert 1: %v", err)
	}
	if err := rs.ClearCheckpoint(context.Background(), projectID, 1); err != nil {
		t.Fatalf("ClearCheckpoint 1: %v", err)
	}
	if err := rs.Insert(context.Background(), projectID, 2, "blobs/hash2", 2, 12, "hash2", false, 0, nil); err != nil {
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

// --- ISS-08: crash-injection coverage for handleSave's step-3 demote -----
//
// handleSave demotes a superseded checkpoint with two plain DB writes --
// RevisionStore.ClearCheckpoint and QuotaStore.ReleaseStorage -- run inside
// one pgx.Tx via their WithTx methods, plus one genuinely external side
// effect, BlobStore.Release, run only after that transaction commits. The
// two tests below exercise exactly that boundary: the first proves the two
// DB writes are truly atomic (a forced failure partway through leaves
// neither applied), the second proves -- and documents -- that a failure in
// the external side effect afterward does NOT and cannot undo the
// already-committed DB writes, matching what handlers.go's handleSave
// actually does (it swallows BlobStore.Release's error with `_ =`, exactly
// as this test does).

func TestClearCheckpointAndReleaseStorageAtomicOnFailure(t *testing.T) {
	rs, projectID := testRevisionStore(t)
	ctx := context.Background()

	if err := rs.Insert(ctx, projectID, 1, "blobs/hash1", 1, 10, "hash1", false, 0, nil); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	pool := openTestPool(t)
	qs := NewQuotaStore(pool)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}

	if err := rs.WithTx(tx).ClearCheckpoint(ctx, projectID, 1); err != nil {
		t.Fatalf("ClearCheckpoint: %v", err)
	}

	// Force a real error on the second write, standing in for whatever
	// makes Quota.ReleaseStorage fail mid-save in production (e.g. a lost
	// connection): an invalid UUID literal for accounts.id, which Postgres
	// rejects with a type error -- deterministic, no mock DB layer needed.
	if err := qs.WithTx(tx).ReleaseStorage(ctx, "not-a-valid-uuid", 10); err == nil {
		t.Fatal("ReleaseStorage with an invalid account id unexpectedly succeeded")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}

	// The point of the test: ClearCheckpoint's write must NOT have survived
	// just because it ran first and, in isolation, succeeded -- before
	// ClearCheckpoint/ReleaseStorage shared a transaction, these were two
	// independent, unwrapped pool.Exec calls with no such guarantee.
	rev, found, err := rs.Get(ctx, projectID, 1)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v", found, err)
	}
	if rev.URI != "blobs/hash1" {
		t.Errorf("revision 1 URI = %q after rollback, want unchanged blobs/hash1 -- ClearCheckpoint's write leaked out of a rolled-back transaction", rev.URI)
	}
}

func TestBlobReleaseFailureDoesNotUndoCommittedDemote(t *testing.T) {
	rs, projectID := testRevisionStore(t)
	ctx := context.Background()

	if err := rs.Insert(ctx, projectID, 1, "blobs/hash1", 1, 10, "hash1", false, 0, nil); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	pool := openTestPool(t)
	qs := NewQuotaStore(pool)
	accountID := insertQuotaTestAccount(t, qs, 1<<30, 50)
	if err := qs.ReserveStorage(ctx, accountID, 10); err != nil {
		t.Fatalf("ReserveStorage: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := rs.WithTx(tx).ClearCheckpoint(ctx, projectID, 1); err != nil {
		t.Fatalf("ClearCheckpoint: %v", err)
	}
	if err := qs.WithTx(tx).ReleaseStorage(ctx, accountID, 10); err != nil {
		t.Fatalf("ReleaseStorage: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Both DB writes are now durable. Simulate BlobStore.Release failing
	// afterward (a hash with no blob_refs row -- e.g. the process crashed
	// before Release ever ran, or Release itself hit an error): this is
	// the disclosed, accepted gap -- Release runs strictly after commit, so
	// nothing can roll the DB writes back at this point even if Release
	// fails. handleSave itself discards this error with `_ =`, same as here.
	b := testBlobStore(t)
	if err := b.Release(ctx, "hash-with-no-blob-refs-row"); err == nil {
		t.Fatal("Release for a nonexistent blob_refs row unexpectedly succeeded")
	}

	// The already-committed demote must stand regardless.
	rev, found, err := rs.Get(ctx, projectID, 1)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v", found, err)
	}
	if rev.URI != "" {
		t.Errorf("revision 1 URI = %q, want empty -- the committed ClearCheckpoint must stand even though the later BlobStore.Release failed", rev.URI)
	}
	usage, err := qs.GetUsage(ctx, accountID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usage.StorageBytesUsed != 0 {
		t.Errorf("StorageBytesUsed = %d, want 0 -- the committed ReleaseStorage must stand even though the later BlobStore.Release failed", usage.StorageBytesUsed)
	}
}
