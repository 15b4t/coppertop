package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrationLockKey is an arbitrary fixed key for a Postgres advisory lock
// (any int64 works; this one has no other meaning) serializing concurrent
// ApplyMigrations callers -- multiple server replicas booting at once, or
// (in this codebase's own test suite) several Go test binaries each calling
// ApplyMigrations against the same dev database in parallel. Without it,
// two callers racing CREATE TABLE for the same not-yet-existing migration
// both fail with a duplicate-object error instead of one winning and the
// other seeing it already applied.
const migrationLockKey = 8412001

// ApplyMigrations applies every migrations/*.sql file, in filename order,
// that isn't already recorded in schema_migrations. Migrations in this
// project are append-only -- once applied, a file is never edited (the same
// non-destructive discipline the rest of the persistence layer follows) --
// so tracking by filename alone is sufficient; there is no need to detect a
// changed file.
//
// Bootstrap case: dev databases from before schema_migrations existed
// already have 0001_init.sql's tables but no record of it. If schema_migrations
// is itself empty and the projects table already exists, 0001_init.sql is
// marked applied without re-running it (its CREATE TABLE statements would
// otherwise fail against the tables that already exist).
func ApplyMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	// pg_advisory_lock is session-scoped: the lock and its matching unlock
	// must run on the exact same connection, which pool.Exec/QueryRow does
	// not guarantee across calls. A single Acquire'd connection is used for
	// the entire operation for that reason.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquiring connection for migration lock: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return fmt.Errorf("acquiring migration advisory lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLockKey) }()

	return applyMigrationsLocked(ctx, conn)
}

func applyMigrationsLocked(ctx context.Context, conn *pgxpool.Conn) error {
	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename   TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("creating schema_migrations: %w", err)
	}

	if err := bootstrapPreExistingSchema(ctx, conn); err != nil {
		return fmt.Errorf("bootstrapping pre-existing schema: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("reading embedded migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var applied bool
		if err := conn.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE filename = $1)`, name,
		).Scan(&applied); err != nil {
			return fmt.Errorf("checking migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		sqlBytes, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("reading migration %s: %w", name, err)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("beginning tx for %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("applying migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (filename) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("recording migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("committing migration %s: %w", name, err)
		}
	}
	return nil
}

func bootstrapPreExistingSchema(ctx context.Context, conn *pgxpool.Conn) error {
	var anyRecorded bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations)`).Scan(&anyRecorded); err != nil {
		return err
	}
	if anyRecorded {
		return nil
	}

	var projectsExists bool
	if err := conn.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_name = 'projects')`,
	).Scan(&projectsExists); err != nil {
		return err
	}
	if !projectsExists {
		return nil
	}

	_, err := conn.Exec(ctx,
		`INSERT INTO schema_migrations (filename) VALUES ('0001_init.sql') ON CONFLICT DO NOTHING`)
	return err
}
