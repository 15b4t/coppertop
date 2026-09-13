package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RevisionStore is the revisions table (see
// docs/architecture/storage-and-revisions.md's "The core model:
// content-addressed blobs + event-sourced revisions"): one row per
// saved, verified revision.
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
// with anything else run on the same tx. Used to make ClearCheckpoint/Demote
// atomic with another store's write against the same tx (see
// QuotaStore.WithTx) -- not needed for Insert/Get/NextRevisionNumber/
// CurrentCheckpoint/LastRetainedCheckpoint/OldestRetainedCheckpoint/
// RetainedCheckpointNumbers/NearestCheckpointAtOrBefore, which are read-only
// or have no other write that must be atomic with them.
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
// (non-checkpoint) revision (see docs/architecture/storage-and-revisions.md)
// -- stored as SQL NULL, not the
// literal empty string, so Get/CurrentCheckpoint's "is this a checkpoint"
// check (uri IS NOT NULL) is unambiguous.
//
// retained marks this revision as a permanently-kept checkpoint (ISS-03,
// see docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning") -- exempt from the demotion handleSave
// otherwise performs unconditionally on the previous checkpoint. commandID
// is this revision's own high-water mark in session_commands
// (store.CommandLog.MaxCommandID at save time), recorded so a later prune
// can use a retained checkpoint's commandID as a safe floor
// (CommandLog.PruneBelow). engineVersions is the set of versioned-behavior
// engines (currently just {"zonefill": zonefill.FillAlgorithmVersion}) that
// produced this checkpoint's content, stored as jsonb -- ShouldPromote
// compares this against the current build's versions to force promotion
// across an engine-version boundary (see
// docs/architecture/storage-and-revisions.md's "Replay purity").
func (r *RevisionStore) Insert(ctx context.Context, projectID string, n int, uri string, docVersion uint64, bytesLen int, sha256Hex string, retained bool, commandID uint64, engineVersions map[string]string) error {
	var uriArg any
	if uri != "" {
		uriArg = uri
	}
	ev, err := marshalEngineVersions(engineVersions)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO revisions (project_id, n, uri, doc_version, bytes, sha256, retained, command_id, engine_versions)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, projectID, n, uriArg, docVersion, bytesLen, sha256Hex, retained, commandID, ev)
	return err
}

// marshalEngineVersions encodes a possibly-nil engine-versions map as jsonb,
// defaulting a nil map to "{}" (never SQL NULL -- the column is NOT NULL
// DEFAULT '{}'::jsonb, migration 0012_retained_checkpoints.sql).
func marshalEngineVersions(m map[string]string) ([]byte, error) {
	if m == nil {
		m = map[string]string{}
	}
	return json.Marshal(m)
}

// Revision is one row of the revisions table, as needed to either serve a
// checkpoint directly (URI non-empty) or reconstruct a superseded revision
// by replay (URI empty), or to drive the retained-
// checkpoint promotion/thinning/pruning decisions (ISS-03).
type Revision struct {
	N              int
	URI            string // "" for a non-checkpoint (event-sourced) revision
	DocVersion     uint64
	Bytes          int
	SHA256Hex      string
	Retained       bool              // true if this is a permanently-kept checkpoint, exempt from demotion
	CommandID      uint64            // this revision's session_commands high-water mark at save time
	EngineVersions map[string]string // versioned-engine tags that produced this checkpoint's content
}

// scanRevision reads the standard revisions-row column set into a Revision,
// shared by every query below so the column list/scan order can't drift out
// of sync between them.
func scanRevision(row pgx.Row) (Revision, error) {
	var rev Revision
	var uri *string
	var commandID *int64
	var ev []byte
	if err := row.Scan(&rev.N, &uri, &rev.DocVersion, &rev.Bytes, &rev.SHA256Hex, &rev.Retained, &commandID, &ev); err != nil {
		return Revision{}, err
	}
	if uri != nil {
		rev.URI = *uri
	}
	if commandID != nil {
		rev.CommandID = uint64(*commandID)
	}
	rev.EngineVersions = map[string]string{}
	if len(ev) > 0 {
		if err := json.Unmarshal(ev, &rev.EngineVersions); err != nil {
			return Revision{}, err
		}
	}
	return rev, nil
}

const revisionColumns = `n, uri, doc_version, bytes, sha256, retained, command_id, engine_versions`

// Get returns revision n of projectID.
func (r *RevisionStore) Get(ctx context.Context, projectID string, n int) (Revision, bool, error) {
	rev, err := scanRevision(r.db.QueryRow(ctx, `
		SELECT `+revisionColumns+` FROM revisions
		WHERE project_id = $1 AND n = $2
	`, projectID, n))
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "not found" is a valid, non-error outcome for this caller shape
	}
	return rev, true, nil
}

// CurrentCheckpoint returns the most recently saved revision that is
// currently kept as a real stored blob (uri IS NOT NULL). Before ISS-03
// this was, by construction, the ONLY such row per project ("always cache
// the latest reconstructed file" policy) -- that is no longer true: a
// retained checkpoint (ISS-03, see docs/architecture/storage-and-revisions.md's
// "Retained checkpoints, promotion, thinning, pruning") also keeps a
// non-null uri indefinitely, so several rows can have a
// real stored blob at once. This method still returns the right thing for
// its actual purpose ("what does the project's live session diff against /
// what does a plain download of 'the current state' serve" -- the highest
// n with a real blob), it just no longer implies uniqueness.
func (r *RevisionStore) CurrentCheckpoint(ctx context.Context, projectID string) (Revision, bool, error) {
	rev, err := scanRevision(r.db.QueryRow(ctx, `
		SELECT `+revisionColumns+` FROM revisions
		WHERE project_id = $1 AND uri IS NOT NULL
		ORDER BY n DESC LIMIT 1
	`, projectID))
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "no checkpoint yet" is a valid, non-error outcome
	}
	return rev, true, nil
}

// LastRetainedCheckpoint returns the most recently saved retained checkpoint
// (ISS-03) -- the byte-accounting anchor ShouldPromote measures "accumulated
// command bytes since" against, and the row whose EngineVersions a new save
// compares itself to for the engine-version-change promotion trigger (see
// docs/architecture/storage-and-revisions.md's "Replay purity (why this
// all has to be argued, not assumed)").
func (r *RevisionStore) LastRetainedCheckpoint(ctx context.Context, projectID string) (Revision, bool, error) {
	rev, err := scanRevision(r.db.QueryRow(ctx, `
		SELECT `+revisionColumns+` FROM revisions
		WHERE project_id = $1 AND retained
		ORDER BY n DESC LIMIT 1
	`, projectID))
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "no retained checkpoint yet" is a valid, non-error outcome
	}
	return rev, true, nil
}

// OldestRetainedCheckpoint returns the least recently saved retained
// checkpoint still standing -- the prune floor (see
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning"): session_commands rows
// below its CommandID are safe to delete because this checkpoint's own blob
// (once verified, see handleSave) can always stand in for them as a replay
// base.
func (r *RevisionStore) OldestRetainedCheckpoint(ctx context.Context, projectID string) (Revision, bool, error) {
	rev, err := scanRevision(r.db.QueryRow(ctx, `
		SELECT `+revisionColumns+` FROM revisions
		WHERE project_id = $1 AND retained
		ORDER BY n ASC LIMIT 1
	`, projectID))
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "no retained checkpoint yet" is a valid, non-error outcome
	}
	return rev, true, nil
}

// RetainedCheckpointNumbers returns the revision numbers of every currently-
// retained checkpoint for projectID, ascending -- cheap input for
// retention.RetainedCheckpointsToKeep's pure thinning-pass logic, which only
// needs the numbers to decide what to keep; full rows are fetched only for
// the ones actually being demoted.
func (r *RevisionStore) RetainedCheckpointNumbers(ctx context.Context, projectID string) ([]int, error) {
	rows, err := r.db.Query(ctx, `SELECT n FROM revisions WHERE project_id = $1 AND retained ORDER BY n ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// NearestCheckpointAtOrBefore returns the newest revision with a real stored
// blob (uri IS NOT NULL -- the current checkpoint or any still-retained one)
// whose doc_version is at or before targetDocVersion. This is
// reconstructRevision's replay base (cmd/server/handlers.go): replaying only
// the commands strictly after this checkpoint's doc_version, instead of
// always from the original upload, is what makes pruning session_commands
// below a retained checkpoint's floor safe (see
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning"; ISS-03's central correctness dependency).
func (r *RevisionStore) NearestCheckpointAtOrBefore(ctx context.Context, projectID string, targetDocVersion uint64) (Revision, bool, error) {
	rev, err := scanRevision(r.db.QueryRow(ctx, `
		SELECT `+revisionColumns+` FROM revisions
		WHERE project_id = $1 AND uri IS NOT NULL AND doc_version <= $2
		ORDER BY doc_version DESC LIMIT 1
	`, projectID, targetDocVersion))
	if err != nil {
		return Revision{}, false, nil //nolint:nilerr // "no checkpoint at or before this doc_version" is a valid, non-error outcome (falls back to the original source)
	}
	return rev, true, nil
}

// ClearCheckpoint nulls out revision n's uri and clears its retained flag,
// demoting it from "checkpoint" (a real stored blob) to an ordinary
// event-sourced marker, reconstructible by replay. Called when a new save
// creates a new checkpoint, superseding this one (handleSave's
// hadPrev-and-not-retained path) -- retained is set false explicitly (not
// just left as-is) so this is idempotent and correct even if called on a row
// that was, unusually, both non-current and (should never happen, but no
// harm in being explicit) still marked retained.
func (r *RevisionStore) ClearCheckpoint(ctx context.Context, projectID string, n int) error {
	_, err := r.db.Exec(ctx, `UPDATE revisions SET uri = NULL, retained = false WHERE project_id = $1 AND n = $2`, projectID, n)
	return err
}

// Demote is ClearCheckpoint under the name the retention thinning pass
// (ISS-03, see docs/architecture/storage-and-revisions.md's "Retained
// checkpoints, promotion, thinning, pruning") actually calls it by: un-retain
// revision n and release its blob's uri, exactly the same one UPDATE
// ClearCheckpoint already performs -- there is no behavioral difference, it
// exists as a named alias so call sites read according to which of the two
// demotion paths they are (superseded-checkpoint demotion vs.
// logarithmic-retention thinning).
func (r *RevisionStore) Demote(ctx context.Context, projectID string, n int) error {
	return r.ClearCheckpoint(ctx, projectID, n)
}
