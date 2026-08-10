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
// carries no parameters.
func (c *CommandLog) Append(ctx context.Context, projectID string, seq uint64, action, targetUUID string, params json.RawMessage) error {
	var uuidArg any
	if targetUUID != "" {
		uuidArg = targetUUID
	}
	_, err := c.pool.Exec(ctx, `
		INSERT INTO session_commands (project_id, seq, action, target_uuid, params_json)
		VALUES ($1, $2, $3, $4, $5)
	`, projectID, seq, action, uuidArg, params)
	return err
}

// Fetch returns every logged command for projectID in seq order, for
// recovery replay (§5.6): re-parse the immutable source, then replay this
// log to reach the same doc_version deterministically.
func (c *CommandLog) Fetch(ctx context.Context, projectID string) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT seq, action, COALESCE(target_uuid::text, ''), params_json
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
		if err := rows.Scan(&lc.Seq, &lc.Action, &lc.TargetUUID, &lc.Params); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}
