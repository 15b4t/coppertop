package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// testPool skips the test unless DATABASE_URL points at a real Postgres
// (e.g. the project's docker-compose instance). Not run in every
// environment -- see backend/.env.example.
func testPool(t *testing.T) *LeaseStore {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed lease test")
	}

	pool, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewLeaseStore(pool)
}

func newTestProject(t *testing.T, ls *LeaseStore) string {
	t.Helper()
	var id string
	err := ls.pool.QueryRow(context.Background(), `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('lease-test', 'file:///dev/null', '99999999', 'pcbnew')
		RETURNING id
	`).Scan(&id)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = ls.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, id)
	})
	return id
}

func TestAcquireLeaseFreshProject(t *testing.T) {
	ls := testPool(t)
	projectID := newTestProject(t, ls)

	info, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if info.Holder != "session-a" {
		t.Errorf("Holder = %q, want session-a", info.Holder)
	}
}

func TestAcquireLeaseHeldByAnother(t *testing.T) {
	ls := testPool(t)
	projectID := newTestProject(t, ls)

	if _, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second); err != nil {
		t.Fatalf("Acquire (a): %v", err)
	}

	info, err := ls.Acquire(context.Background(), projectID, "session-b", 30*time.Second)
	if !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("Acquire (b) err = %v, want ErrLeaseHeld", err)
	}
	if info.Holder != "session-a" {
		t.Errorf("reported holder = %q, want session-a", info.Holder)
	}
}

func TestAcquireLeaseAfterExpiry(t *testing.T) {
	ls := testPool(t)
	projectID := newTestProject(t, ls)

	// A negative TTL leaves the lease already expired.
	if _, err := ls.Acquire(context.Background(), projectID, "session-a", -1*time.Second); err != nil {
		t.Fatalf("Acquire (a): %v", err)
	}

	info, err := ls.Acquire(context.Background(), projectID, "session-b", 30*time.Second)
	if err != nil {
		t.Fatalf("Acquire (b) after expiry: %v", err)
	}
	if info.Holder != "session-b" {
		t.Errorf("Holder = %q, want session-b (takeover after expiry)", info.Holder)
	}
}

func TestReleaseLease(t *testing.T) {
	ls := testPool(t)
	projectID := newTestProject(t, ls)

	if _, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if err := ls.Release(context.Background(), projectID, "session-a"); err != nil {
		t.Fatalf("Release: %v", err)
	}

	info, err := ls.Acquire(context.Background(), projectID, "session-b", 30*time.Second)
	if err != nil {
		t.Fatalf("Acquire (b) after release: %v", err)
	}
	if info.Holder != "session-b" {
		t.Errorf("Holder = %q, want session-b", info.Holder)
	}
}

func TestHeartbeatViaReacquire(t *testing.T) {
	ls := testPool(t)
	projectID := newTestProject(t, ls)

	if _, err := ls.Acquire(context.Background(), projectID, "session-a", 1*time.Second); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	// A heartbeat is just Acquire called again by the current holder,
	// extending the expiry before it lapses.
	info, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second)
	if err != nil {
		t.Fatalf("Acquire (renew): %v", err)
	}
	if time.Until(info.ExpiresAt) < 20*time.Second {
		t.Errorf("ExpiresAt not extended: %v", info.ExpiresAt)
	}
}
