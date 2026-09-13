package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"sort"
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
//
// ISS-04: routerFor used to cache a router indefinitely -- "open" meant
// "opened once since process start," not "someone is editing," so a
// project's memory was never reclaimed short of deletion. See
// docs/architecture/session-and-protocol.md's "Session residency and
// eviction" section for the decision (single-instance with a documented
// RAM ceiling, not multi-instance sticky routing) this eviction policy
// implements.
type Registry[T ws.Handler] struct {
	mu      sync.Mutex
	routers map[string]*routerEntry[T]

	load func(ctx context.Context, projectID string) (T, error)

	// touchOpened records that projectID was just opened (QA-2), so the
	// dashboard can feature the project the user is actually using rather
	// than the one merely created most recently. Called from HandleConnect
	// only -- a real WS connect is the one unambiguous "the user opened
	// this" signal; the one-shot HTTP handlers that also call routerFor
	// (save, export, DRC, ...) are not opens and must not bump this.
	touchOpened func(ctx context.Context, projectID string)

	// idleTimeout and maxResident are ISS-04's two eviction knobs; either
	// zero disables the corresponding mechanism. See EvictionConfig
	// (main.go) for where these come from and why they're env-configurable
	// rather than hardcoded.
	idleTimeout time.Duration
	maxResident int
}

// routerEntry is what Registry actually caches: the router plus enough
// bookkeeping to decide, without touching T itself, whether it's safe to
// evict. connCount is the number of currently-open *ws.Conn using this
// router; a router is only ever eligible for eviction at connCount == 0.
// This isn't a heuristic -- evicting one with connCount > 0 would silently
// drop every message its live connections send afterward, since
// HandleMessage/HandleClose look the router up by project ID and do
// nothing on a cache miss (see their own bodies below).
type routerEntry[T ws.Handler] struct {
	router     T
	lastActive time.Time
	connCount  int
}

func newRegistry[T ws.Handler](
	load func(ctx context.Context, projectID string) (T, error),
	touchOpened func(ctx context.Context, projectID string),
	evictionCfg EvictionConfig,
) *Registry[T] {
	return &Registry[T]{
		routers:     make(map[string]*routerEntry[T]),
		load:        load,
		touchOpened: touchOpened,
		idleTimeout: evictionCfg.IdleTimeout,
		maxResident: evictionCfg.MaxResidentSessions,
	}
}

// touchProjectOpened updates projects.last_opened_at for projectID.
// Best-effort: a failure here should never refuse or tear down the WS
// connection that triggered it, so callers log and continue rather than
// propagate the error.
func touchProjectOpened(pool *pgxpool.Pool) func(ctx context.Context, projectID string) {
	return func(ctx context.Context, projectID string) {
		if _, err := pool.Exec(ctx, `UPDATE projects SET last_opened_at = now() WHERE id = $1`, projectID); err != nil {
			log.Printf("registry: recording last_opened_at for project %s: %v", projectID, err)
		}
	}
}

// routerFor returns the cached router for projectID, calling load to
// build and cache it on first use. Called both by HandleConnect (a real WS
// connection) and directly by one-shot HTTP handlers (save, export, DRC,
// manufacturing readiness, sync-pcb, netlist, ...) that need a project's
// live session without holding a connection open -- so this method must
// never touch connCount itself; only HandleConnect/HandleClose do, since
// only they know a *ws.Conn's real lifetime.
func (reg *Registry[T]) routerFor(ctx context.Context, projectID string) (T, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	reg.evictLocked()

	if e, ok := reg.routers[projectID]; ok {
		e.lastActive = time.Now()
		return e.router, nil
	}

	r, err := reg.load(ctx, projectID)
	if err != nil {
		var zero T
		return zero, err
	}

	reg.routers[projectID] = &routerEntry[T]{router: r, lastActive: time.Now()}
	return r, nil
}

func (reg *Registry[T]) cachedRouter(projectID string) (T, bool) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	e, ok := reg.routers[projectID]
	if !ok {
		var zero T
		return zero, false
	}
	e.lastActive = time.Now()
	return e.router, true
}

// evict drops a cached router, if any, so a deleted or re-uploaded
// project's in-memory session doesn't linger reachable. Unconditional
// (unlike idle eviction) -- the project is gone, so connCount no longer
// matters.
func (reg *Registry[T]) evict(projectID string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	delete(reg.routers, projectID)
}

// evictLocked drops idle routers and, if the registry has grown past
// maxResident, the oldest additional idle ones on top. Piggybacked on
// every routerFor call (itself invoked on every new WS connect and every
// one-shot HTTP handler that touches a project) rather than a background
// goroutine or ticker: this codebase has no periodic-goroutine pattern
// anywhere yet, connects/requests are frequent enough to sweep promptly,
// and running it under the exact same lock as the cache lookup it
// piggybacks on makes eviction race-free by construction -- a sweep can
// never interleave with a connect for the same project, since both require
// this same mutex. Caller must hold reg.mu.
func (reg *Registry[T]) evictLocked() {
	if reg.idleTimeout > 0 {
		now := time.Now()
		for id, e := range reg.routers {
			if e.connCount == 0 && now.Sub(e.lastActive) > reg.idleTimeout {
				delete(reg.routers, id)
			}
		}
	}
	if reg.maxResident > 0 && len(reg.routers) > reg.maxResident {
		reg.evictOldestIdleLocked(len(reg.routers) - reg.maxResident)
	}
}

// evictOldestIdleLocked evicts up to n entries with zero active
// connections, oldest lastActive first -- the resident-count backstop for
// handling many concurrently *active* projects at once (ISS-04's "total
// resident bytes LRU," approximated by project count rather than measured
// bytes: nothing in this codebase exposes a live per-session byte-size
// hook today; see backend/bench_results/README.md for the offline corpus
// measurement that exists instead, and docs/architecture.md for why count
// was chosen over bytes for this pass). Never evicts a project with an
// active connection, regardless of how far over maxResident the registry
// is -- eviction safety depends on connCount == 0, not on this cap; if
// every resident project is actively connected, the registry simply stays
// over maxResident until one closes.
//
// Soft cap, not a hard ceiling: evictLocked runs before routerFor decides
// whether this call will insert a new entry (a cache hit inserts nothing),
// so a run of distinct new projects arriving back-to-back can leave the
// registry oscillating at maxResident+1 rather than settling exactly at
// maxResident. Acceptable for a backstop; not worth the extra bookkeeping
// to make exact.
func (reg *Registry[T]) evictOldestIdleLocked(n int) {
	type candidate struct {
		id         string
		lastActive time.Time
	}
	var candidates []candidate
	for id, e := range reg.routers {
		if e.connCount == 0 {
			candidates = append(candidates, candidate{id, e.lastActive})
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].lastActive.Before(candidates[j].lastActive) })
	for i := 0; i < n && i < len(candidates); i++ {
		delete(reg.routers, candidates[i].id)
	}
}

// HandleConnect implements ws.Handler.
func (reg *Registry[T]) HandleConnect(c *ws.Conn) {
	r, err := reg.routerFor(context.Background(), c.ProjectID)
	if err != nil {
		log.Printf("registry: loading project %s: %v", c.ProjectID, err)
		c.Close()
		return
	}

	reg.mu.Lock()
	if e, ok := reg.routers[c.ProjectID]; ok {
		e.connCount++
		e.lastActive = time.Now()
	}
	reg.mu.Unlock()

	if reg.touchOpened != nil {
		reg.touchOpened(context.Background(), c.ProjectID)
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
	reg.mu.Lock()
	e, ok := reg.routers[c.ProjectID]
	if ok {
		if e.connCount > 0 {
			e.connCount--
		}
		e.lastActive = time.Now()
	}
	reg.mu.Unlock()

	if ok {
		e.router.HandleClose(c)
	}
}

// ProjectRegistry caches one ws.SessionRouter per project (the board's
// editing session). Aliased rather than a distinct type so every existing
// `*ProjectRegistry` call site keeps compiling unchanged.
type ProjectRegistry = Registry[*ws.SessionRouter]

func newProjectRegistry(pool *pgxpool.Pool, objStore store.ObjectStore, evictionCfg EvictionConfig) *ProjectRegistry {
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
		doc, err := kicad.ParseAsPCB(parseCtx, string(src))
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
	}, touchProjectOpened(pool), evictionCfg)
}

func readAll(ctx context.Context, objStore store.ObjectStore, key string) ([]byte, error) {
	rc, err := objStore.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}
