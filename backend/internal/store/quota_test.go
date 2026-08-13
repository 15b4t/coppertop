package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
)

// testQuotaStore skips unless DATABASE_URL is set (same pattern as
// lease_test.go's testPool).
func testQuotaStore(t *testing.T) *QuotaStore {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed quota test")
	}
	pool, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewQuotaStore(pool)
}

func randomHex(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func insertQuotaTestAccount(t *testing.T, q *QuotaStore, quotaBytes int64, projectLimit int) string {
	t.Helper()
	var id string
	err := q.pool.QueryRow(context.Background(), `
		INSERT INTO accounts (email, password_hash, storage_quota_bytes, project_count_limit)
		VALUES ($1, 'unusable', $2, $3)
		RETURNING id
	`, "quota-test-"+randomHex(t)+"@example.com", quotaBytes, projectLimit).Scan(&id)
	if err != nil {
		t.Fatalf("insert test account: %v", err)
	}
	t.Cleanup(func() {
		_, _ = q.pool.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, id)
	})
	return id
}

func TestReserveStorageWithinQuota(t *testing.T) {
	q := testQuotaStore(t)
	acct := insertQuotaTestAccount(t, q, 1000, 10)

	if err := q.ReserveStorage(context.Background(), acct, 400); err != nil {
		t.Fatalf("ReserveStorage: %v", err)
	}
	usage, err := q.GetUsage(context.Background(), acct)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usage.StorageBytesUsed != 400 {
		t.Errorf("StorageBytesUsed = %d, want 400", usage.StorageBytesUsed)
	}
}

func TestReserveStorageExceedingQuotaIsRejectedWithoutIncrementing(t *testing.T) {
	q := testQuotaStore(t)
	acct := insertQuotaTestAccount(t, q, 1000, 10)

	if err := q.ReserveStorage(context.Background(), acct, 600); err != nil {
		t.Fatalf("first ReserveStorage: %v", err)
	}
	if err := q.ReserveStorage(context.Background(), acct, 500); !errors.Is(err, ErrStorageQuotaExceeded) {
		t.Fatalf("second ReserveStorage err = %v, want ErrStorageQuotaExceeded", err)
	}

	usage, err := q.GetUsage(context.Background(), acct)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usage.StorageBytesUsed != 600 {
		t.Errorf("StorageBytesUsed = %d, want 600 (rejected reservation must not increment)", usage.StorageBytesUsed)
	}
}

func TestReleaseStorage(t *testing.T) {
	q := testQuotaStore(t)
	acct := insertQuotaTestAccount(t, q, 1000, 10)

	if err := q.ReserveStorage(context.Background(), acct, 400); err != nil {
		t.Fatalf("ReserveStorage: %v", err)
	}
	if err := q.ReleaseStorage(context.Background(), acct, 400); err != nil {
		t.Fatalf("ReleaseStorage: %v", err)
	}
	usage, err := q.GetUsage(context.Background(), acct)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usage.StorageBytesUsed != 0 {
		t.Errorf("StorageBytesUsed = %d, want 0 after release", usage.StorageBytesUsed)
	}
}

func TestReserveProjectSlot(t *testing.T) {
	q := testQuotaStore(t)
	acct := insertQuotaTestAccount(t, q, 1_000_000, 2)

	if err := q.ReserveProjectSlot(context.Background(), acct); err != nil {
		t.Fatalf("first ReserveProjectSlot: %v", err)
	}
	if err := q.ReserveProjectSlot(context.Background(), acct); err != nil {
		t.Fatalf("second ReserveProjectSlot: %v", err)
	}
	if err := q.ReserveProjectSlot(context.Background(), acct); !errors.Is(err, ErrProjectCountExceeded) {
		t.Fatalf("third ReserveProjectSlot err = %v, want ErrProjectCountExceeded", err)
	}

	usage, err := q.GetUsage(context.Background(), acct)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usage.ProjectCount != 2 {
		t.Errorf("ProjectCount = %d, want 2 (rejected reservation must not increment)", usage.ProjectCount)
	}

	if err := q.ReleaseProjectSlot(context.Background(), acct); err != nil {
		t.Fatalf("ReleaseProjectSlot: %v", err)
	}
	if err := q.ReserveProjectSlot(context.Background(), acct); err != nil {
		t.Errorf("ReserveProjectSlot after release: %v", err)
	}
}
