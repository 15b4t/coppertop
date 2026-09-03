package store

import (
	"context"
	"errors"
	"fmt"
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
// projects table. The board and the schematic each get their own lease
// row (write_lease_session_id/write_lease_expires_at and
// sch_write_lease_session_id/sch_write_lease_expires_at, the latter added
// by migration 0007_schematic_session.sql) so a user can hold both at
// once, since they're two independent documents -- but the state machine
// itself is identical, so one struct backs both, parameterised on which
// column pair to act against.
type LeaseStore struct {
	pool       *pgxpool.Pool
	holderCol  string
	expiresCol string
}

// NewLeaseStore wraps an existing pool for the board's write lease; it
// does not own the pool's lifecycle.
func NewLeaseStore(pool *pgxpool.Pool) *LeaseStore {
	return &LeaseStore{pool: pool, holderCol: "write_lease_session_id", expiresCol: "write_lease_expires_at"}
}

// NewSchematicLeaseStore wraps an existing pool for the schematic's write
// lease -- same contract as NewLeaseStore, scoped to the sch_ columns.
func NewSchematicLeaseStore(pool *pgxpool.Pool) *LeaseStore {
	return &LeaseStore{pool: pool, holderCol: "sch_write_lease_session_id", expiresCol: "sch_write_lease_expires_at"}
}

// Acquire claims projectID's write lease for sessionID if the lease is
// currently unheld, expired, or already held by sessionID (a heartbeat
// renewal is just Acquire called again). ttl is normally 30s (§5.4). On
// failure it returns the current holder's info alongside ErrLeaseHeld.
func (s *LeaseStore) Acquire(ctx context.Context, projectID, sessionID string, ttl time.Duration) (LeaseInfo, error) {
	expiresAt := time.Now().Add(ttl)
	query := fmt.Sprintf(`
		UPDATE projects
		SET %[1]s = $2, %[2]s = $3
		WHERE id = $1
		  AND (%[1]s IS NULL
		       OR %[2]s < now()
		       OR %[1]s = $2)
		RETURNING %[1]s, %[2]s
	`, s.holderCol, s.expiresCol)
	row := s.pool.QueryRow(ctx, query, projectID, sessionID, expiresAt)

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
	query := fmt.Sprintf(`SELECT %[1]s, %[2]s FROM projects WHERE id = $1`, s.holderCol, s.expiresCol)
	var info LeaseInfo
	err := s.pool.QueryRow(ctx, query, projectID).Scan(&info.Holder, &info.ExpiresAt)
	if err != nil {
		return LeaseInfo{}, err
	}
	return info, ErrLeaseHeld
}

// Release clears the lease if sessionID currently holds it, e.g. on a
// clean disconnect, so a waiting session doesn't have to wait out the full
// TTL.
func (s *LeaseStore) Release(ctx context.Context, projectID, sessionID string) error {
	query := fmt.Sprintf(`
		UPDATE projects
		SET %[1]s = NULL, %[2]s = NULL
		WHERE id = $1 AND %[1]s = $2
	`, s.holderCol, s.expiresCol)
	_, err := s.pool.Exec(ctx, query, projectID, sessionID)
	return err
}
