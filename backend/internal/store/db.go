// Package store implements Postgres access (projects, revisions,
// session_commands) and immutable object storage for source uploads and
// saved revisions. See docs/architecture_phase_01.md §3, §5.4, §5.6, §7.4.
package store

import (
	"context"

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
