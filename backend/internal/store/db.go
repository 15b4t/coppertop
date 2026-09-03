// Package store implements Postgres access (projects, revisions,
// session_commands) and immutable object storage for source uploads and
// saved revisions. See docs/architecture/phase_01.md §3, §5.4, §5.6, §7.4.
package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open opens a connection pool to Postgres and verifies connectivity. dsn is
// a standard "postgres://user:pass@host:port/dbname" connection string.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// DBTX is the subset of *pgxpool.Pool's query surface that this package's
// stores actually use. Both *pgxpool.Pool and pgx.Tx satisfy it with
// identical method signatures, so a store built on DBTX can run either
// standalone (bare pool, each call its own implicit transaction) or bound to
// a caller-supplied pgx.Tx via a store's WithTx method -- which is how two
// stores' writes (e.g. RevisionStore.ClearCheckpoint and
// QuotaStore.ReleaseStorage) are made atomic with each other: bind both to
// the same tx, run both, then commit once.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	// Query is used by RevisionStore.RetainedCheckpointNumbers (ISS-03), the
	// first DBTX caller needing a multi-row result set. *pgxpool.Pool and
	// pgx.Tx both already satisfy this with an identical signature, same as
	// Exec/QueryRow above.
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}
