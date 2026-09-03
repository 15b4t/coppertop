package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LoggedCommand is one row of session_commands, as needed for recovery
// replay (§5.6).
type LoggedCommand struct {
	CommandID  uint64 // server-assigned identity (migration 0009_command_id.sql); the real row identity/ordering key, independent of the client-assigned, per-connection Seq below.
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

// Append inserts one command and returns its server-assigned command_id
// (migration 0009_command_id.sql) -- the real, globally auto-incrementing
// row identity, independent of seq (a per-connection, client-assigned
// counter that restarts at 1 on every reconnect, ISS-01). targetUUID may be
// "" for actions with no single target (UNDO/REDO); params must be non-nil
// (session_commands.params_json is NOT NULL) -- pass json.RawMessage("{}")
// when a command carries no parameters. docVersion is the Session's
// DocVersion *after* applying this command (the fixed order, §5.5, is
// patch -> doc_version++ -> append) -- recorded explicitly (architecture Δ2)
// so "reconstruct state as of doc_version D" is a precise query.
//
// Before command_id existed, this doc comment explained doc_version's
// existence by pointing at the same root problem this migration actually
// fixes: seq is a per-connection counter with no guarantee of forming an
// unbroken 1..N sequence across reconnects, so it was unsafe as a basis for
// data-integrity-critical reconstruction or as a database primary key.
// doc_version still matters for FetchUpTo's "as of revision D" query, but
// command_id -- not doc_version, and never seq -- is now the row's actual
// identity and the correct thing to ORDER BY for "every command in the
// order they were really appended."
func (c *CommandLog) Append(ctx context.Context, projectID string, seq uint64, action, targetUUID string, params json.RawMessage, docVersion uint64) (uint64, error) {
	var uuidArg any
	if targetUUID != "" {
		uuidArg = targetUUID
	}
	var commandID uint64
	err := c.pool.QueryRow(ctx, `
		INSERT INTO session_commands (project_id, seq, action, target_uuid, params_json, doc_version)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING command_id
	`, projectID, seq, action, uuidArg, params, docVersion).Scan(&commandID)
	return commandID, err
}

// Fetch returns every logged command for projectID in command_id order (the
// row's real, server-assigned identity, ISS-01 -- seq is only a
// per-connection ordering/idempotency hint and is not safe to ORDER BY
// across reconnects), for recovery replay (§5.6): re-parse the immutable
// source, then replay this log to reach the same doc_version deterministically.
func (c *CommandLog) Fetch(ctx context.Context, projectID string) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT command_id, seq, action, COALESCE(target_uuid::text, ''), params_json, doc_version
		FROM session_commands
		WHERE project_id = $1
		ORDER BY command_id
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LoggedCommand
	for rows.Next() {
		var lc LoggedCommand
		if err := rows.Scan(&lc.CommandID, &lc.Seq, &lc.Action, &lc.TargetUUID, &lc.Params, &lc.DocVersion); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}

// FetchUpTo returns every logged command for projectID with doc_version <=
// targetDocVersion, ordered by command_id (the row's real identity, ISS-01)
// -- the precise subset needed to reconstruct the file exactly as it was at
// that revision (architecture Δ2), as opposed to Fetch's "everything, for a
// fresh session catching up to the current state" use case. doc_version
// stays the filter (each applied command bumps it by exactly 1, so
// "doc_version <= D" is still the correct "as of revision D" predicate);
// only the ordering changed, since seq/doc_version are no longer assumed to
// be a safe global ordering key on their own.
func (c *CommandLog) FetchUpTo(ctx context.Context, projectID string, targetDocVersion uint64) ([]LoggedCommand, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT command_id, seq, action, COALESCE(target_uuid::text, ''), params_json, doc_version
		FROM session_commands
		WHERE project_id = $1 AND doc_version <= $2
		ORDER BY command_id
	`, projectID, targetDocVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LoggedCommand
	for rows.Next() {
		var lc LoggedCommand
		if err := rows.Scan(&lc.CommandID, &lc.Seq, &lc.Action, &lc.TargetUUID, &lc.Params, &lc.DocVersion); err != nil {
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
// seq) primary key) -- note that constraint no longer exists as of
// migration 0009_command_id.sql (seq no longer needs uniqueness at the DB
// layer), but LogSyncedMutation still needs a seq value that has never been
// used before for this project, since it feeds the same in-memory
// (project_id, seq)-keyed idempotency check every WS-originated command
// does.
func (c *CommandLog) MaxSeq(ctx context.Context, projectID string) (uint64, error) {
	var maxSeq uint64
	err := c.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM session_commands WHERE project_id = $1`, projectID,
	).Scan(&maxSeq)
	return maxSeq, err
}

// MaxCommandID returns the highest command_id already logged for projectID,
// or 0 if none has been logged yet -- what a router reports as
// "last-applied command_id" on BOARD_LOAD/reconnect (view.BoardLoadMeta's
// LastCommandID field), mirroring MaxSeq's shape but against the real,
// server-assigned row identity instead of the per-connection seq counter.
func (c *CommandLog) MaxCommandID(ctx context.Context, projectID string) (uint64, error) {
	var maxCommandID uint64
	err := c.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(command_id), 0) FROM session_commands WHERE project_id = $1`, projectID,
	).Scan(&maxCommandID)
	return maxCommandID, err
}
