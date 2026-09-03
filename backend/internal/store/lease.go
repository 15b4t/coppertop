package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrLeaseHeld is returned when another session currently holds an
// unexpired write lease.
var ErrLeaseHeld = errors.New("store: write lease held by another session")

// LeaseInfo describes a project's current write-lease state. FenceToken
// (ISS-09) is a monotonic value that only advances when the lease is
// actually granted to a *different* session than whoever held it
// immediately before -- a same-session renewal (Acquire called again by its
// current holder, the heartbeat renewLeaseUntilClosed performs) never
// advances it, since the client is never told about a bare renewal
// (ws.SessionRouter.renewLeaseUntilClosed only sends a fresh LEASE frame on
// failure) and so has no way to learn a new token if one were minted here.
// Nor does the very first Acquire ever made for a project (nobody held it
// before, so there's no real previous holder to fence out) -- this keeps a
// project's fence token at its zero value for as long as it has ever had
// exactly one write-lease holder, which is the common case and matches the
// zero value ws.Envelope.FenceToken already defaults to for any client that
// omits the field entirely.
type LeaseInfo struct {
	Holder     string
	ExpiresAt  time.Time
	FenceToken uint64
}

// LeaseStore implements the write-lease state machine (§5.4) against the
// projects table. The board and the schematic each get their own lease
// row (write_lease_session_id/write_lease_expires_at/fence_token and
// sch_write_lease_session_id/sch_write_lease_expires_at/sch_fence_token,
// the latter added by migrations 0007_schematic_session.sql and
// 0011_lease_fence_token.sql) so a user can hold both at once, since
// they're two independent documents -- but the state machine itself is
// identical, so one struct backs both, parameterised on which column
// triple to act against.
type LeaseStore struct {
	pool       *pgxpool.Pool
	holderCol  string
	expiresCol string
	fenceCol   string
}

// NewLeaseStore wraps an existing pool for the board's write lease; it
// does not own the pool's lifecycle.
func NewLeaseStore(pool *pgxpool.Pool) *LeaseStore {
	return &LeaseStore{pool: pool, holderCol: "write_lease_session_id", expiresCol: "write_lease_expires_at", fenceCol: "fence_token"}
}

// NewSchematicLeaseStore wraps an existing pool for the schematic's write
// lease -- same contract as NewLeaseStore, scoped to the sch_ columns.
func NewSchematicLeaseStore(pool *pgxpool.Pool) *LeaseStore {
	return &LeaseStore{pool: pool, holderCol: "sch_write_lease_session_id", expiresCol: "sch_write_lease_expires_at", fenceCol: "sch_fence_token"}
}

// Acquire claims projectID's write lease for sessionID if the lease is
// currently unheld, expired, or already held by sessionID (a heartbeat
// renewal is just Acquire called again). ttl is normally 30s (§5.4). On
// failure it returns the current holder's info alongside ErrLeaseHeld.
//
// previousHolder reports who held the lease immediately before this call
// (the empty string if nobody did), captured in the same statement as the
// grant so there's no race window between reading the old value and writing
// the new one. It is only meaningful when err is nil -- a failed Acquire
// didn't change anything, so there is no "handoff" to report. Callers use
// this to detect a real handoff (previousHolder != "" && previousHolder !=
// the newly-granted sessionID) and react to it (ISS-07: clearing a live
// Session's undo/redo history on handoff, since those stacks are scoped to
// "whoever is currently the write-lease holder," not to any one session
// forever).
func (s *LeaseStore) Acquire(ctx context.Context, projectID, sessionID string, ttl time.Duration) (info LeaseInfo, previousHolder string, err error) {
	expiresAt := time.Now().Add(ttl)
	query := fmt.Sprintf(`
		WITH prev AS (
			SELECT %[1]s AS holder FROM projects WHERE id = $1
		)
		UPDATE projects
		SET %[1]s = $2,
		    %[2]s = $3,
		    %[3]s = CASE
		        WHEN projects.%[1]s IS NOT NULL
		             AND projects.%[1]s IS DISTINCT FROM $2
		        THEN projects.%[3]s + 1
		        ELSE projects.%[3]s
		    END
		FROM prev
		WHERE projects.id = $1
		  AND (projects.%[1]s IS NULL
		       OR projects.%[2]s < now()
		       OR projects.%[1]s = $2)
		RETURNING projects.%[1]s, projects.%[2]s, projects.%[3]s, prev.holder
	`, s.holderCol, s.expiresCol, s.fenceCol)
	row := s.pool.QueryRow(ctx, query, projectID, sessionID, expiresAt)

	var prevHolder sql.NullString
	if scanErr := row.Scan(&info.Holder, &info.ExpiresAt, &info.FenceToken, &prevHolder); scanErr != nil {
		if errors.Is(scanErr, pgx.ErrNoRows) {
			curr, currErr := s.current(ctx, projectID)
			return curr, "", currErr
		}
		return LeaseInfo{}, "", scanErr
	}
	if prevHolder.Valid {
		previousHolder = prevHolder.String
	}
	return info, previousHolder, nil
}

func (s *LeaseStore) current(ctx context.Context, projectID string) (LeaseInfo, error) {
	query := fmt.Sprintf(`SELECT %[1]s, %[2]s, %[3]s FROM projects WHERE id = $1`, s.holderCol, s.expiresCol, s.fenceCol)
	var info LeaseInfo
	err := s.pool.QueryRow(ctx, query, projectID).Scan(&info.Holder, &info.ExpiresAt, &info.FenceToken)
	if err != nil {
		return LeaseInfo{}, err
	}
	return info, ErrLeaseHeld
}

// Release marks the lease held by sessionID as expired, e.g. on a clean
// disconnect, so a waiting session doesn't have to wait out the full TTL.
//
// This deliberately leaves the holder column set to sessionID rather than
// nulling it out (an earlier version of this method did null it): a fresh
// Acquire's previousHolder reporting (see Acquire's doc comment) reads
// whatever this column holds immediately before the grant, and one of the
// real handoff scenarios ISS-07 needs to catch is exactly "a stale
// connection's Detach/Release losing a race with a fresh Attach" -- if
// Release nulled the column and won that race, the fresh Attach's Acquire
// would see no previous holder and incorrectly conclude nobody's undo
// history needs clearing. Only advancing the expiry keeps the WHERE clause
// above treating the lease as available (§5.4's contract callers observe is
// unchanged) while preserving who last held it for the next Acquire to see.
func (s *LeaseStore) Release(ctx context.Context, projectID, sessionID string) error {
	query := fmt.Sprintf(`
		UPDATE projects
		SET %[1]s = now() - interval '1 second'
		WHERE id = $1 AND %[2]s = $2
	`, s.expiresCol, s.holderCol)
	_, err := s.pool.Exec(ctx, query, projectID, sessionID)
	return err
}
