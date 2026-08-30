package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schsession"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

// SchematicRegistry is ProjectRegistry's schematic-side counterpart:
// lazily loads and caches one ws.SchematicRouter per project, dispatching
// ws.Handler callbacks by each Conn's ProjectID -- a completely separate
// cache/lock from ProjectRegistry's own (a project's board and schematic
// sessions are two independent in-memory documents, migration
// 0007_schematic_session.sql's own rationale).
type SchematicRegistry struct {
	mu      sync.Mutex
	routers map[string]*ws.SchematicRouter

	pool      *pgxpool.Pool
	blobStore *store.BlobStore
	leases    *store.SchematicLeaseStore
	log       *store.SchematicCommandLog
}

func newSchematicRegistry(pool *pgxpool.Pool, blobStore *store.BlobStore) *SchematicRegistry {
	return &SchematicRegistry{
		routers:   make(map[string]*ws.SchematicRouter),
		pool:      pool,
		blobStore: blobStore,
		leases:    store.NewSchematicLeaseStore(pool),
		log:       store.NewSchematicCommandLog(pool),
	}
}

// routerFor returns the cached router for projectID, loading it from the
// project's current schematic blob and replaying the schematic command log
// on first use -- mirrors ProjectRegistry.routerFor exactly, against
// sch_uri/sch_kicad_version instead of source_uri/kicad_version.
//
// A project with no schematic yet (sch_uri IS NULL) has no session to
// build: the caller must have created one first via the existing
// POST /api/projects/{id}/schematic upload path (Slice 1) before a WS
// connection can attach -- this registry doesn't materialize an empty
// schematic document itself (no NewBlankSchematic exists, and guessing one
// into existence risks fabricating file-format facts this project's own
// discipline forbids).
func (reg *SchematicRegistry) routerFor(ctx context.Context, projectID string) (*ws.SchematicRouter, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	if r, ok := reg.routers[projectID]; ok {
		return r, nil
	}

	var schURI, kicadVersion *string
	err := reg.pool.QueryRow(ctx,
		`SELECT sch_uri, sch_kicad_version FROM projects WHERE id = $1`, projectID,
	).Scan(&schURI, &kicadVersion)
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
	src, err := reg.blobStore.Get(ctx, hash)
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

	logged, err := reg.log.Fetch(ctx, projectID)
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

	router := ws.NewSchematicRouter(sess, reg.leases, reg.log, leaseTTL)
	router.ForceReadOnly = kicadVersion == nil || !kicad.IsSupportedSchematicVersion(*kicadVersion)

	reg.routers[projectID] = router
	return router, nil
}

func (reg *SchematicRegistry) cachedRouter(projectID string) *ws.SchematicRouter {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.routers[projectID]
}

// evict drops a cached router, so a re-uploaded or deleted project's
// stale in-memory schematic session doesn't linger reachable.
func (reg *SchematicRegistry) evict(projectID string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	delete(reg.routers, projectID)
}

// HandleConnect implements ws.Handler.
func (reg *SchematicRegistry) HandleConnect(c *ws.Conn) {
	router, err := reg.routerFor(context.Background(), c.ProjectID)
	if err != nil {
		log.Printf("schematic registry: loading project %s: %v", c.ProjectID, err)
		c.Close()
		return
	}
	router.HandleConnect(c)
}

// HandleMessage implements ws.Handler.
func (reg *SchematicRegistry) HandleMessage(c *ws.Conn, msg []byte) {
	if router := reg.cachedRouter(c.ProjectID); router != nil {
		router.HandleMessage(c, msg)
	}
}

// HandleClose implements ws.Handler.
func (reg *SchematicRegistry) HandleClose(c *ws.Conn) {
	if router := reg.cachedRouter(c.ProjectID); router != nil {
		router.HandleClose(c)
	}
}
