package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// leaseConstructors covers both lease column pairs LeaseStore can be
// parameterised over, so the shared state machine is verified once
// against each real column pair instead of trusting they behave
// identically just because the code is shared.
var leaseConstructors = map[string]func(*pgxpool.Pool) *LeaseStore{
	"board":     NewLeaseStore,
	"schematic": NewSchematicLeaseStore,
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
	for name, newStore := range leaseConstructors {
		t.Run(name, func(t *testing.T) {
			ls := newStore(openTestPool(t))
			projectID := newTestProject(t, ls)

			info, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second)
			if err != nil {
				t.Fatalf("Acquire: %v", err)
			}
			if info.Holder != "session-a" {
				t.Errorf("Holder = %q, want session-a", info.Holder)
			}
		})
	}
}

func TestAcquireLeaseHeldByAnother(t *testing.T) {
	for name, newStore := range leaseConstructors {
		t.Run(name, func(t *testing.T) {
			ls := newStore(openTestPool(t))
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
		})
	}
}

func TestAcquireLeaseAfterExpiry(t *testing.T) {
	for name, newStore := range leaseConstructors {
		t.Run(name, func(t *testing.T) {
			ls := newStore(openTestPool(t))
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
		})
	}
}

func TestReleaseLease(t *testing.T) {
	for name, newStore := range leaseConstructors {
		t.Run(name, func(t *testing.T) {
			ls := newStore(openTestPool(t))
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
		})
	}
}

func TestHeartbeatViaReacquire(t *testing.T) {
	for name, newStore := range leaseConstructors {
		t.Run(name, func(t *testing.T) {
			ls := newStore(openTestPool(t))
			projectID := newTestProject(t, ls)

			if _, err := ls.Acquire(context.Background(), projectID, "session-a", 1*time.Second); err != nil {
				t.Fatalf("Acquire: %v", err)
			}
			// A heartbeat is just Acquire called again by the current
			// holder, extending the expiry before it lapses.
			info, err := ls.Acquire(context.Background(), projectID, "session-a", 30*time.Second)
			if err != nil {
				t.Fatalf("Acquire (renew): %v", err)
			}
			if time.Until(info.ExpiresAt) < 20*time.Second {
				t.Errorf("ExpiresAt not extended: %v", info.ExpiresAt)
			}
		})
	}
}

// TestLeaseColumnsIndependent confirms the board and schematic leases are
// genuinely independent state -- acquiring one must never affect the
// other, since a user can hold both at once (migration
// 0007_schematic_session.sql's rationale for the separate column pair).
func TestLeaseColumnsIndependent(t *testing.T) {
	pool := openTestPool(t)
	board := NewLeaseStore(pool)
	schematic := NewSchematicLeaseStore(pool)
	projectID := newTestProject(t, board)

	if _, err := board.Acquire(context.Background(), projectID, "board-holder", 30*time.Second); err != nil {
		t.Fatalf("board Acquire: %v", err)
	}

	// The schematic lease must still be free even though the board lease
	// is held by a different session.
	info, err := schematic.Acquire(context.Background(), projectID, "schematic-holder", 30*time.Second)
	if err != nil {
		t.Fatalf("schematic Acquire: %v", err)
	}
	if info.Holder != "schematic-holder" {
		t.Errorf("schematic Holder = %q, want schematic-holder", info.Holder)
	}

	// And releasing the schematic lease must not touch the board's.
	if err := schematic.Release(context.Background(), projectID, "schematic-holder"); err != nil {
		t.Fatalf("schematic Release: %v", err)
	}
	if _, err := board.Acquire(context.Background(), projectID, "someone-else", 30*time.Second); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("board Acquire after schematic release, err = %v, want ErrLeaseHeld (board lease should be untouched)", err)
	}
}
