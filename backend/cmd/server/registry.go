package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

const leaseTTL = 30 * time.Second

// ProjectRegistry lazily loads and caches one ws.SessionRouter per
// project, then dispatches ws.Handler callbacks to the right router based
// on each Conn's ProjectID. It implements ws.Handler itself so one Hub can
// serve every project.
//
// Known limitation: a single mutex guards the whole registry, including
// while a project is being loaded (source fetch + parse + log replay).
// Loading project A blocks HandleConnect for an unrelated project B for
// the duration. Acceptable for Phase 1's expected connection volume; a
// per-project lock would remove this if it ever matters.
type ProjectRegistry struct {
	mu      sync.Mutex
	routers map[string]*ws.SessionRouter

	pool     *pgxpool.Pool
	objStore store.ObjectStore
	leases   *store.LeaseStore
	log      *store.CommandLog
}

func newProjectRegistry(pool *pgxpool.Pool, objStore store.ObjectStore) *ProjectRegistry {
	return &ProjectRegistry{
		routers:  make(map[string]*ws.SessionRouter),
		pool:     pool,
		objStore: objStore,
		leases:   store.NewLeaseStore(pool),
		log:      store.NewCommandLog(pool),
	}
}

// routerFor returns the cached router for projectID, loading it from the
// immutable source and replaying the command log (§5.6) on first use.
func (reg *ProjectRegistry) routerFor(ctx context.Context, projectID string) (*ws.SessionRouter, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	if r, ok := reg.routers[projectID]; ok {
		return r, nil
	}

	var sourceKey, kicadVersion string
	err := reg.pool.QueryRow(ctx,
		`SELECT source_uri, kicad_version FROM projects WHERE id = $1`, projectID,
	).Scan(&sourceKey, &kicadVersion)
	if err != nil {
		return nil, fmt.Errorf("loading project row: %w", err)
	}

	src, err := readAll(ctx, reg.objStore, sourceKey)
	if err != nil {
		return nil, fmt.Errorf("reading source: %w", err)
	}

	parseCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	doc, err := kicad.Parse(parseCtx, string(src))
	if err != nil {
		return nil, fmt.Errorf("parsing source: %w", err)
	}

	sess := session.New(projectID, projectID, doc)

	logged, err := reg.log.Fetch(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("fetching command log: %w", err)
	}
	entries := make([]session.ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = session.ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	if err := session.Replay(sess, entries); err != nil {
		return nil, fmt.Errorf("replaying command log: %w", err)
	}

	router := ws.NewSessionRouter(sess, reg.leases, reg.log, leaseTTL)
	router.ForceReadOnly = !kicad.IsSupportedVersion(kicadVersion)

	reg.routers[projectID] = router
	return router, nil
}

func (reg *ProjectRegistry) cachedRouter(projectID string) *ws.SessionRouter {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.routers[projectID]
}

// evict drops a cached router, if any, so a deleted project's in-memory
// session doesn't linger reachable after its DB row and blobs are gone.
func (reg *ProjectRegistry) evict(projectID string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	delete(reg.routers, projectID)
}

// HandleConnect implements ws.Handler.
func (reg *ProjectRegistry) HandleConnect(c *ws.Conn) {
	router, err := reg.routerFor(context.Background(), c.ProjectID)
	if err != nil {
		log.Printf("registry: loading project %s: %v", c.ProjectID, err)
		c.Close()
		return
	}
	router.HandleConnect(c)
}

// HandleMessage implements ws.Handler.
func (reg *ProjectRegistry) HandleMessage(c *ws.Conn, msg []byte) {
	if router := reg.cachedRouter(c.ProjectID); router != nil {
		router.HandleMessage(c, msg)
	}
}

// HandleClose implements ws.Handler.
func (reg *ProjectRegistry) HandleClose(c *ws.Conn) {
	if router := reg.cachedRouter(c.ProjectID); router != nil {
		router.HandleClose(c)
	}
}

func readAll(ctx context.Context, objStore store.ObjectStore, key string) ([]byte, error) {
	rc, err := objStore.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}
