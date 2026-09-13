package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schsession"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

// SchematicRegistry caches one ws.SchematicRouter per project (the
// schematic's editing session), via the same generic Registry shell
// ProjectRegistry uses -- a completely separate cache from
// ProjectRegistry's own (a project's board and schematic sessions are two
// independent in-memory documents, migration 0007_schematic_session.sql's
// own rationale). Aliased rather than a distinct type so every existing
// `*SchematicRegistry` call site keeps compiling unchanged.
type SchematicRegistry = Registry[*ws.SchematicRouter]

// A project with no schematic yet (sch_uri IS NULL) has no session to
// build: the caller must have created one first via the existing
// POST /api/projects/{id}/schematic upload path (Slice 1) before a WS
// connection can attach -- this registry doesn't materialize an empty
// schematic document itself (no NewBlankSchematic exists, and guessing one
// into existence risks fabricating file-format facts this project's own
// discipline forbids).
func newSchematicRegistry(pool *pgxpool.Pool, blobStore *store.BlobStore, evictionCfg EvictionConfig) *SchematicRegistry {
	leases := store.NewSchematicLeaseStore(pool)
	commandLog := store.NewSchematicCommandLog(pool)
	quota := store.NewQuotaStore(pool)

	return newRegistry(func(ctx context.Context, projectID string) (*ws.SchematicRouter, error) {
		var schURI, kicadVersion *string
		var accountID string
		err := pool.QueryRow(ctx,
			`SELECT sch_uri, sch_kicad_version, account_id FROM projects WHERE id = $1`, projectID,
		).Scan(&schURI, &kicadVersion, &accountID)
		if err != nil {
			return nil, fmt.Errorf("loading project row: %w", err)
		}
		if schURI == nil || *schURI == "" {
			return nil, fmt.Errorf("project %s has no schematic yet", projectID)
		}

		hash, ok := store.ParseBlobKey(*schURI)
		if !ok {
			return nil, fmt.Errorf("malformed sch_uri")
		}
		src, err := blobStore.Get(ctx, hash)
		if err != nil {
			return nil, fmt.Errorf("reading schematic source: %w", err)
		}

		parseCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		doc, err := kicad.ParseAs(parseCtx, string(src), kicad.RootKiCadSch)
		if err != nil {
			return nil, fmt.Errorf("parsing schematic source: %w", err)
		}

		sess := schsession.New(projectID, projectID, doc)

		logged, err := commandLog.Fetch(ctx, projectID)
		if err != nil {
			return nil, fmt.Errorf("fetching schematic command log: %w", err)
		}
		entries := make([]schsession.ReplayEntry, len(logged))
		for i, lc := range logged {
			entries[i] = schsession.ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
		}
		if err := schsession.Replay(sess, entries); err != nil {
			return nil, fmt.Errorf("replaying schematic command log: %w", err)
		}

		router := ws.NewSchematicRouter(sess, leases, commandLog, leaseTTL)
		router.ForceReadOnly = kicadVersion == nil || !kicad.IsSupportedSchematicVersion(*kicadVersion)
		// ISS-10: see registry.go's newProjectRegistry -- same free
		// account-id threading off the query this load function already
		// makes once per project.
		router.AccountID = accountID
		router.Quota = quota
		return router, nil
	}, touchProjectOpened(pool), evictionCfg)
}
