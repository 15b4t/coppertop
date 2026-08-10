package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrLeaseHeld is returned when another session currently holds an
// unexpired write lease.
var ErrLeaseHeld = errors.New("store: write lease held by another session")

// LeaseInfo describes a project's current write-lease state.
type LeaseInfo struct {
	Holder    string
	ExpiresAt time.Time
}

// LeaseStore implements the write-lease state machine (§5.4) against the
// projects table's write_lease_session_id/write_lease_expires_at columns,
// so lease state survives a process restart and is correct across
// replicas.
type LeaseStore struct {
	pool *pgxpool.Pool
}

// NewLeaseStore wraps an existing pool; it does not own the pool's lifecycle.
func NewLeaseStore(pool *pgxpool.Pool) *LeaseStore {
	return &LeaseStore{pool: pool}
}

// Acquire claims projectID's write lease for sessionID if the lease is
// currently unheld, expired, or already held by sessionID (a heartbeat
// renewal is just Acquire called again). ttl is normally 30s (§5.4). On
// failure it returns the current holder's info alongside ErrLeaseHeld.
func (s *LeaseStore) Acquire(ctx context.Context, projectID, sessionID string, ttl time.Duration) (LeaseInfo, error) {
	expiresAt := time.Now().Add(ttl)
	row := s.pool.QueryRow(ctx, `
		UPDATE projects
		SET write_lease_session_id = $2, write_lease_expires_at = $3
		WHERE id = $1
		  AND (write_lease_session_id IS NULL
		       OR write_lease_expires_at < now()
		       OR write_lease_session_id = $2)
		RETURNING write_lease_session_id, write_lease_expires_at
	`, projectID, sessionID, expiresAt)

	var info LeaseInfo
	if err := row.Scan(&info.Holder, &info.ExpiresAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s.current(ctx, projectID)
		}
		return LeaseInfo{}, err
	}
	return info, nil
}

func (s *LeaseStore) current(ctx context.Context, projectID string) (LeaseInfo, error) {
	var info LeaseInfo
	err := s.pool.QueryRow(ctx,
		`SELECT write_lease_session_id, write_lease_expires_at FROM projects WHERE id = $1`,
		projectID,
	).Scan(&info.Holder, &info.ExpiresAt)
	if err != nil {
		return LeaseInfo{}, err
	}
	return info, ErrLeaseHeld
}

// Release clears the lease if sessionID currently holds it, e.g. on a
// clean disconnect, so a waiting session doesn't have to wait out the full
// TTL.
func (s *LeaseStore) Release(ctx context.Context, projectID, sessionID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE projects
		SET write_lease_session_id = NULL, write_lease_expires_at = NULL
		WHERE id = $1 AND write_lease_session_id = $2
	`, projectID, sessionID)
	return err
}
