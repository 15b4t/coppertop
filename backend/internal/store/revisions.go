package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RevisionStore is the revisions table (§7.4 point 4): one row per saved,
// verified revision.
type RevisionStore struct {
	pool *pgxpool.Pool
}

// NewRevisionStore wraps an existing pool; it does not own the pool's
// lifecycle.
func NewRevisionStore(pool *pgxpool.Pool) *RevisionStore {
	return &RevisionStore{pool: pool}
}

// NextRevisionNumber returns the next revision number for projectID
// (1 if it has none yet).
func (r *RevisionStore) NextRevisionNumber(ctx context.Context, projectID string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(n), 0) + 1 FROM revisions WHERE project_id = $1`,
		projectID,
	).Scan(&n)
	return n, err
}

// Insert records a verified revision.
func (r *RevisionStore) Insert(ctx context.Context, projectID string, n int, uri string, docVersion uint64, bytesLen int, sha256Hex string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO revisions (project_id, n, uri, doc_version, bytes, sha256)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, projectID, n, uri, docVersion, bytesLen, sha256Hex)
	return err
}
