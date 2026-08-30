package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LoggedCommand is one row of session_commands, as needed for recovery
// replay (§5.6).
type LoggedCommand struct {
	Seq        uint64
	Action     string
	TargetUUID string // "" for actions with no target, e.g. UNDO/REDO
	Params     json.RawMessage
	DocVersion uint64
}

// CommandLog is the append-only session_commands log (§5.5, §5.6): the
// server appends a command here before sending ACK, never after.
type CommandLog struct {
	pool *pgxpool.Pool
}

// NewCommandLog wraps an existing pool; it does not own the pool's lifecycle.
func NewCommandLog(pool *pgxpool.Pool) *CommandLog {
	return &CommandLog{pool: pool}
}

// Append inserts one command. targetUUID may be "" for actions with no
// single target (UNDO/REDO); params must be non-nil (session_commands.
// params_json is NOT NULL) -- pass json.RawMessage("{}") when a command
// carries no parameters. docVersion is the Session's DocVersion *after*
// applying this command (the fixed order, §5.5, is patch -> doc_version++ ->
// append) -- recorded explicitly (architecture Δ2) so "reconstruct state as
// of doc_version D" is a precise query, rather than relying on seq forming
// an unbroken 1..N sequence across reconnects, which this project's own
// docs don't guarantee (seq is a per-connection counter).
func (c *CommandLog) Append(ctx context.Context, projectID string, seq uint64, action, targetUUID string, params json.RawMessage, docVersion uint64) error {
	var uuidArg any
	if targetUUID != "" {
		uuidArg = targetUUID
	}
	_, err := c.pool.Exec(ctx, `
		INSERT INTO session_commands (project_id, seq, action, target_uuid, params_json, doc_version)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, projectID, seq, action, uuidArg, params, docVersion)
	return err
}

// Fetch returns every logged command for projectID in seq order, for
// recovery replay (§5.6): re-parse the immutable source, then replay this
// log to reach the same doc_version deterministically.
func (c *CommandLog) Fetch(ctx context.Context, projectID string) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT seq, action, COALESCE(target_uuid::text, ''), params_json, doc_version
		FROM session_commands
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

// FetchUpTo returns every logged command for projectID with doc_version <=
// targetDocVersion, in doc_version order -- the precise subset needed to
// reconstruct the file exactly as it was at that revision (architecture Δ2),
// as opposed to Fetch's "everything, for a fresh session catching up to the
// current state" use case.
func (c *CommandLog) FetchUpTo(ctx context.Context, projectID string, targetDocVersion uint64) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT seq, action, COALESCE(target_uuid::text, ''), params_json, doc_version
		FROM session_commands
		WHERE project_id = $1 AND doc_version <= $2
		ORDER BY doc_version
	`, projectID, targetDocVersion)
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

// MaxSeq returns the highest seq already logged for projectID, or 0 if
// none has been logged yet -- for a caller that needs to log a batch of
// mutations outside a live WS connection's own monotonic seq counter
// (Phase 3 slice 5's update-PCB-from-schematic sync,
// ws.SessionRouter.LogSyncedMutation's own doc comment explains why a
// fixed or reused seq value would violate session_commands' (project_id,
// seq) primary key).
func (c *CommandLog) MaxSeq(ctx context.Context, projectID string) (uint64, error) {
	var maxSeq uint64
	err := c.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM session_commands WHERE project_id = $1`, projectID,
	).Scan(&maxSeq)
	return maxSeq, err
}
