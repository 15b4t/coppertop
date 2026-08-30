package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SchematicLeaseStore is LeaseStore's schematic-side counterpart: the
// identical write-lease state machine (§5.4), scoped to
// projects.sch_write_lease_session_id/sch_write_lease_expires_at
// (migration 0007_schematic_session.sql) instead of the board's own
// columns -- a separate lease row so a user can hold the board's write
// lease and the schematic's write lease at the same time, since they're
// two independent documents.
type SchematicLeaseStore struct {
	pool *pgxpool.Pool
}

// NewSchematicLeaseStore wraps an existing pool; it does not own the
// pool's lifecycle.
func NewSchematicLeaseStore(pool *pgxpool.Pool) *SchematicLeaseStore {
	return &SchematicLeaseStore{pool: pool}
}

// Acquire claims projectID's schematic write lease for sessionID -- same
// contract as LeaseStore.Acquire.
func (s *SchematicLeaseStore) Acquire(ctx context.Context, projectID, sessionID string, ttl time.Duration) (LeaseInfo, error) {
	expiresAt := time.Now().Add(ttl)
	row := s.pool.QueryRow(ctx, `
		UPDATE projects
		SET sch_write_lease_session_id = $2, sch_write_lease_expires_at = $3
		WHERE id = $1
		  AND (sch_write_lease_session_id IS NULL
		       OR sch_write_lease_expires_at < now()
		       OR sch_write_lease_session_id = $2)
		RETURNING sch_write_lease_session_id, sch_write_lease_expires_at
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

func (s *SchematicLeaseStore) current(ctx context.Context, projectID string) (LeaseInfo, error) {
	var info LeaseInfo
	err := s.pool.QueryRow(ctx,
		`SELECT sch_write_lease_session_id, sch_write_lease_expires_at FROM projects WHERE id = $1`,
		projectID,
	).Scan(&info.Holder, &info.ExpiresAt)
	if err != nil {
		return LeaseInfo{}, err
	}
	return info, ErrLeaseHeld
}

// Release clears the schematic lease if sessionID currently holds it.
func (s *SchematicLeaseStore) Release(ctx context.Context, projectID, sessionID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE projects
		SET sch_write_lease_session_id = NULL, sch_write_lease_expires_at = NULL
		WHERE id = $1 AND sch_write_lease_session_id = $2
	`, projectID, sessionID)
	return err
}
