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

// Registry lazily loads and caches one per-project router of type T,
// then dispatches ws.Handler callbacks to the right router based on each
// Conn's ProjectID. It implements ws.Handler itself so one Hub can serve
// every project. The board and the schematic each get their own Registry
// instance (ProjectRegistry/SchematicRegistry below, via load functions
// that build genuinely different router/session types against genuinely
// different columns and blobs) -- this generic shell is only the
// caching/dispatch mechanism they both need, shared once instead of
// copy-pasted.
//
// Known limitation: a single mutex guards the whole registry, including
// while a project is being loaded (source fetch + parse + log replay).
// Loading project A blocks HandleConnect for an unrelated project B for
// the duration. Acceptable for Phase 1's expected connection volume; a
// per-project lock would remove this if it ever matters.
type Registry[T ws.Handler] struct {
	mu      sync.Mutex
	routers map[string]T

	load func(ctx context.Context, projectID string) (T, error)
}

func newRegistry[T ws.Handler](load func(ctx context.Context, projectID string) (T, error)) *Registry[T] {
	return &Registry[T]{routers: make(map[string]T), load: load}
}

// routerFor returns the cached router for projectID, calling load to
// build and cache it on first use.
func (reg *Registry[T]) routerFor(ctx context.Context, projectID string) (T, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	if r, ok := reg.routers[projectID]; ok {
		return r, nil
	}

	r, err := reg.load(ctx, projectID)
	if err != nil {
		var zero T
		return zero, err
	}

	reg.routers[projectID] = r
	return r, nil
}

func (reg *Registry[T]) cachedRouter(projectID string) (T, bool) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	r, ok := reg.routers[projectID]
	return r, ok
}

// evict drops a cached router, if any, so a deleted or re-uploaded
// project's in-memory session doesn't linger reachable.
func (reg *Registry[T]) evict(projectID string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	delete(reg.routers, projectID)
}

// HandleConnect implements ws.Handler.
func (reg *Registry[T]) HandleConnect(c *ws.Conn) {
	r, err := reg.routerFor(context.Background(), c.ProjectID)
	if err != nil {
		log.Printf("registry: loading project %s: %v", c.ProjectID, err)
		c.Close()
		return
	}
	r.HandleConnect(c)
}

// HandleMessage implements ws.Handler.
func (reg *Registry[T]) HandleMessage(c *ws.Conn, msg []byte) {
	if r, ok := reg.cachedRouter(c.ProjectID); ok {
		r.HandleMessage(c, msg)
	}
}

// HandleClose implements ws.Handler.
func (reg *Registry[T]) HandleClose(c *ws.Conn) {
	if r, ok := reg.cachedRouter(c.ProjectID); ok {
		r.HandleClose(c)
	}
}

// ProjectRegistry caches one ws.SessionRouter per project (the board's
// editing session). Aliased rather than a distinct type so every existing
// `*ProjectRegistry` call site keeps compiling unchanged.
type ProjectRegistry = Registry[*ws.SessionRouter]

func newProjectRegistry(pool *pgxpool.Pool, objStore store.ObjectStore) *ProjectRegistry {
	leases := store.NewLeaseStore(pool)
	commandLog := store.NewCommandLog(pool)
	quota := store.NewQuotaStore(pool)

	return newRegistry(func(ctx context.Context, projectID string) (*ws.SessionRouter, error) {
		var sourceKey, kicadVersion, accountID string
		err := pool.QueryRow(ctx,
			`SELECT source_uri, kicad_version, account_id FROM projects WHERE id = $1`, projectID,
		).Scan(&sourceKey, &kicadVersion, &accountID)
		if err != nil {
			return nil, fmt.Errorf("loading project row: %w", err)
		}

		src, err := readAll(ctx, objStore, sourceKey)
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

		logged, err := commandLog.Fetch(ctx, projectID)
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

		router := ws.NewSessionRouter(sess, leases, commandLog, leaseTTL)
		router.ForceReadOnly = !kicad.IsSupportedVersion(kicadVersion)
		// ISS-10: AccountID/Quota ride along on the same project-row query
		// routerFor already makes once per project (account_id added to the
		// SELECT above) and are cached on the router for the process
		// lifetime -- no extra per-mutation DB lookup to attribute a
		// command-log row to its owning account.
		router.AccountID = accountID
		router.Quota = quota
		return router, nil
	})
}

func readAll(ctx context.Context, objStore store.ObjectStore, key string) ([]byte, error) {
	rc, err := objStore.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}
