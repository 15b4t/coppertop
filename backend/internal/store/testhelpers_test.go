package store

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// openTestPool skips unless DATABASE_URL is set, opens a real Postgres pool,
// and applies every migration (idempotent, and safe to call from several
// test binaries concurrently -- ApplyMigrations serializes via an advisory
// lock) so this package's own tests are self-sufficient and don't depend on
// some other package's test happening to run first in the same `go test
// ./...` invocation.
func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed test")
	}
	pool, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}
	return pool
}
