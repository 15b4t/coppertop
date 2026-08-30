package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SchematicCommandLog is CommandLog's schematic-side counterpart: the
// identical append-only log discipline (§5.5, §5.6), scoped to
// schematic_commands (migration 0007_schematic_session.sql) instead of
// session_commands -- a separate table so a project's board and schematic
// each restart their own (project_id, seq) sequence independently.
//
// Unlike CommandLog, this does not yet expose a FetchUpTo-equivalent
// (reconstructing an arbitrary past schematic revision on demand) -- this
// slice's own revisioning need is "replay from source to the current
// doc_version on session load" only (mirrors LoadFS/routerFor's own use of
// plain Fetch, not the reconstruct.go path handleDownloadRevision uses for
// the board). A disclosed, narrower scope than the board side, revisit if
// a future feature needs to serve an old schematic revision on demand.
type SchematicCommandLog struct {
	pool *pgxpool.Pool
}

// NewSchematicCommandLog wraps an existing pool; it does not own the
// pool's lifecycle.
func NewSchematicCommandLog(pool *pgxpool.Pool) *SchematicCommandLog {
	return &SchematicCommandLog{pool: pool}
}

// Append inserts one command -- same contract as CommandLog.Append.
func (c *SchematicCommandLog) Append(ctx context.Context, projectID string, seq uint64, action, targetUUID string, params json.RawMessage, docVersion uint64) error {
	var uuidArg any
	if targetUUID != "" {
		uuidArg = targetUUID
	}
	_, err := c.pool.Exec(ctx, `
		INSERT INTO schematic_commands (project_id, seq, action, target_uuid, params_json, doc_version)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, projectID, seq, action, uuidArg, params, docVersion)
	return err
}

// Fetch returns every logged command for projectID in seq order.
func (c *SchematicCommandLog) Fetch(ctx context.Context, projectID string) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT seq, action, COALESCE(target_uuid::text, ''), params_json, doc_version
		FROM schematic_commands
		WHERE project_id = $1
		ORDER BY seq
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LoggedCommand
	for rows.Next() {
		var lc LoggedCommand
		if err := rows.Scan(&lc.Seq, &lc.Action, &lc.TargetUUID, &lc.Params, &lc.DocVersion); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}
