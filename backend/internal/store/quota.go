package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrStorageQuotaExceeded is returned by QuotaStore.ReserveStorage when
// reserving n more bytes would put an account over its storage_quota_bytes.
var ErrStorageQuotaExceeded = errors.New("storage quota exceeded")

// ErrProjectCountExceeded is returned by QuotaStore.ReserveProjectSlot when
// an account is already at its project_count_limit.
var ErrProjectCountExceeded = errors.New("project count limit exceeded")

// QuotaStore enforces per-account storage and project-count quotas
// (R-ACC-5, R-ACC-9, S2-7). Every reservation is a single conditional UPDATE
// -- check and increment happen atomically in one statement, so concurrent
// requests from the same account can't both pass a check-then-increment
// race, and a request that would exceed quota never increments the counter
// at all (S2-7: rejected *before* any counter is incremented, not rejected
// after an increment is rolled back).
type QuotaStore struct {
	db DBTX
}

// NewQuotaStore wraps an existing pool; it does not own the pool's
// lifecycle.
func NewQuotaStore(pool *pgxpool.Pool) *QuotaStore {
	return &QuotaStore{db: pool}
}

// WithTx returns a QuotaStore whose writes run on tx instead of the
// underlying pool, so a call made through it commits or rolls back together
// with anything else run on the same tx -- e.g. ReleaseStorage bound to the
// same tx as RevisionStore.WithTx's ClearCheckpoint, so demoting a
// superseded checkpoint and giving back the storage it held either both
// apply or neither does (ISS-08).
func (q *QuotaStore) WithTx(tx pgx.Tx) *QuotaStore {
	return &QuotaStore{db: tx}
}

// ReserveStorage atomically increments accountID's storage_bytes_used by n,
// but only if the result would not exceed storage_quota_bytes. Call this
// before writing any bytes to the object store; on any subsequent failure
// to actually write those bytes, call ReleaseStorage with the same n to
// give the reservation back.
func (q *QuotaStore) ReserveStorage(ctx context.Context, accountID string, n int64) error {
	if n <= 0 {
		return nil
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE accounts
		SET storage_bytes_used = storage_bytes_used + $2
		WHERE id = $1 AND storage_bytes_used + $2 <= storage_quota_bytes
	`, accountID, n)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrStorageQuotaExceeded
	}
	return nil
}

// ReleaseStorage decrements accountID's storage_bytes_used by n, undoing a
// reservation whose corresponding write never actually happened (e.g. the
// object store returned an error after ReserveStorage already succeeded).
func (q *QuotaStore) ReleaseStorage(ctx context.Context, accountID string, n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := q.db.Exec(ctx, `
		UPDATE accounts SET storage_bytes_used = storage_bytes_used - $2 WHERE id = $1
	`, accountID, n)
	return err
}

// ReserveProjectSlot atomically increments accountID's project_count, but
// only if the result would not exceed project_count_limit. Call before
// inserting a new projects row; call ReleaseProjectSlot if the insert (or
// anything downstream of it) ends up failing.
func (q *QuotaStore) ReserveProjectSlot(ctx context.Context, accountID string) error {
	tag, err := q.db.Exec(ctx, `
		UPDATE accounts
		SET project_count = project_count + 1
		WHERE id = $1 AND project_count + 1 <= project_count_limit
	`, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrProjectCountExceeded
	}
	return nil
}

// ReleaseProjectSlot decrements accountID's project_count by one, undoing a
// reservation whose corresponding project row never actually got created,
// or (once project deletion exists) freeing a slot when a project is
// deleted.
func (q *QuotaStore) ReleaseProjectSlot(ctx context.Context, accountID string) error {
	_, err := q.db.Exec(ctx, `
		UPDATE accounts SET project_count = project_count - 1 WHERE id = $1
	`, accountID)
	return err
}

// IncrementCommandRows adds n to accountID's command_rows_used (ISS-10,
// migration 0010_command_rows_quota.sql): a plain, unconditional counter,
// not a checked reservation like ReserveStorage/ReserveProjectSlot -- there
// is no command_rows_limit to enforce against yet, this is visibility only
// (the same "read path established, not yet wired to enforcement or an
// endpoint" state GetUsage's doc comment already describes for the
// original two counters). Callers on the mutation hot path
// (ws.SessionRouter.applyLocked/LogSyncedMutation,
// ws.SchematicRouter.applyLocked) treat a failure here as best-effort and
// log rather than fail the mutation: undercounting a billing metric on a
// transient DB error is an acceptable, disclosed gap, but blocking a
// user's edit on it would not be.
func (q *QuotaStore) IncrementCommandRows(ctx context.Context, accountID string, n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := q.db.Exec(ctx, `
		UPDATE accounts SET command_rows_used = command_rows_used + $2 WHERE id = $1
	`, accountID, n)
	return err
}

// Usage is an account's current quota state, for surfacing to the client
// (R-ACC-5: "surfaced proactively in the UI") -- not yet wired to an
// endpoint in this phase's backend-first build order, but the read path is
// established here so that endpoint is a thin wrapper when it's added.
type Usage struct {
	StorageBytesUsed  int64
	StorageQuotaBytes int64
	ProjectCount      int
	ProjectCountLimit int
	// CommandRowsUsed is the ISS-10 command-log-row counter (session_commands
	// + schematic_commands rows attributed to this account) -- also not yet
	// wired to an endpoint, and unlike the fields above it has no paired
	// *_limit column at all yet: there is no enforced cap on it, only
	// visibility (IncrementCommandRows's own doc comment).
	CommandRowsUsed int64
}

// GetUsage returns accountID's current quota usage.
func (q *QuotaStore) GetUsage(ctx context.Context, accountID string) (Usage, error) {
	var u Usage
	err := q.db.QueryRow(ctx, `
		SELECT storage_bytes_used, storage_quota_bytes, project_count, project_count_limit, command_rows_used
		FROM accounts WHERE id = $1
	`, accountID).Scan(&u.StorageBytesUsed, &u.StorageQuotaBytes, &u.ProjectCount, &u.ProjectCountLimit, &u.CommandRowsUsed)
	return u, err
}
