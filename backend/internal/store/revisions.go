package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RevisionStore is the revisions table (§7.4 point 4): one row per saved,
// verified revision.
type RevisionStore struct {
	db DBTX
}

// NewRevisionStore wraps an existing pool; it does not own the pool's
// lifecycle.
func NewRevisionStore(pool *pgxpool.Pool) *RevisionStore {
	return &RevisionStore{db: pool}
}

// WithTx returns a RevisionStore whose writes run on tx instead of the
// underlying pool, so a call made through it commits or rolls back together
// with anything else run on the same tx. Used to make ClearCheckpoint
// atomic with another store's write against the same tx (see
// QuotaStore.WithTx) -- not needed for Insert/Get/NextRevisionNumber/
// CurrentCheckpoint, which have no other write that must be atomic with
// them.
func (r *RevisionStore) WithTx(tx pgx.Tx) *RevisionStore {
	return &RevisionStore{db: tx}
}

// NextRevisionNumber returns the next revision number for projectID
// (1 if it has none yet).
func (r *RevisionStore) NextRevisionNumber(ctx context.Context, projectID string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(n), 0) + 1 FROM revisions WHERE project_id = $1`,
		projectID,
	).Scan(&n)
	return n, err
}

// Insert records a verified revision. uri may be "" for an event-sourced
// (non-checkpoint) revision (architecture Δ2) -- stored as SQL NULL, not the
// literal empty string, so Get/CurrentCheckpoint's "is this a checkpoint"
// check (uri IS NOT NULL) is unambiguous.
func (r *RevisionStore) Insert(ctx context.Context, projectID string, n int, uri string, docVersion uint64, bytesLen int, sha256Hex string) error {
	var uriArg any
	if uri != "" {
		uriArg = uri
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO revisions (project_id, n, uri, doc_version, bytes, sha256)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, projectID, n, uriArg, docVersion, bytesLen, sha256Hex)
	return err
}

// Revision is one row of the revisions table, as needed to either serve a
// checkpoint directly (URI non-empty) or reconstruct a superseded revision
// by replay (URI empty -- architecture Δ2).
type Revision struct {
	N          int
	URI        string // "" for a non-checkpoint (event-sourced) revision
	DocVersion uint64
	Bytes      int
	SHA256Hex  string
}

// Get returns revision n of projectID.
func (r *RevisionStore) Get(ctx context.Context, projectID string, n int) (Revision, bool, error) {
	var rev Revision
	var uri *string
	err := r.db.QueryRow(ctx, `
		SELECT n, uri, doc_version, bytes, sha256 FROM revisions
		WHERE project_id = $1 AND n = $2
	`, projectID, n).Scan(&rev.N, &uri, &rev.DocVersion, &rev.Bytes, &rev.SHA256Hex)
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "not found" is a valid, non-error outcome for this caller shape
	}
	if uri != nil {
		rev.URI = *uri
	}
	return rev, true, nil
}

// CurrentCheckpoint returns the one revision (if any) currently kept as a
// real stored blob -- by construction, at most one per project, the most
// recently saved (architecture Δ2's "always cache the latest reconstructed
// file" policy).
func (r *RevisionStore) CurrentCheckpoint(ctx context.Context, projectID string) (Revision, bool, error) {
	var rev Revision
	var uri string
	err := r.db.QueryRow(ctx, `
		SELECT n, uri, doc_version, bytes, sha256 FROM revisions
		WHERE project_id = $1 AND uri IS NOT NULL
		ORDER BY n DESC LIMIT 1
	`, projectID).Scan(&rev.N, &uri, &rev.DocVersion, &rev.Bytes, &rev.SHA256Hex)
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "no checkpoint yet" is a valid, non-error outcome
	}
	rev.URI = uri
	return rev, true, nil
}

// ClearCheckpoint nulls out revision n's uri, demoting it from "checkpoint"
// (a real stored blob) to an ordinary event-sourced marker, reconstructible
// by replay from the source. Called when a new save creates a new
// checkpoint, superseding this one.
func (r *RevisionStore) ClearCheckpoint(ctx context.Context, projectID string, n int) error {
	_, err := r.db.Exec(ctx, `UPDATE revisions SET uri = NULL WHERE project_id = $1 AND n = $2`, projectID, n)
	return err
}
