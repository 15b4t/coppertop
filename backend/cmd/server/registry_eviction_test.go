package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

// fakeHandler is a minimal ws.Handler for exercising Registry's eviction
// mechanics without a real WebSocket connection or a real SessionRouter --
// Registry itself never calls a method on the cached T, only on the *ws.Conn
// it's given, so a handler that just counts calls is enough.
type fakeHandler struct {
	mu       sync.Mutex
	connects int
	messages int
	closes   int
}

func (f *fakeHandler) HandleConnect(_ *ws.Conn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connects++
}

func (f *fakeHandler) HandleMessage(_ *ws.Conn, _ []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages++
}

func (f *fakeHandler) HandleClose(_ *ws.Conn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
}

func newFakeRegistry(cfg EvictionConfig) *Registry[*fakeHandler] {
	return newRegistry(func(_ context.Context, _ string) (*fakeHandler, error) {
		return &fakeHandler{}, nil
	}, nil, cfg)
}

// resident reports whether projectID is currently cached, via direct map
// access under the lock -- deliberately not cachedRouter, which touches
// lastActive as a side effect and would undo a test's deliberate aging of
// an entry.
func resident(reg *Registry[*fakeHandler], projectID string) bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	_, ok := reg.routers[projectID]
	return ok
}

func age(reg *Registry[*fakeHandler], projectID string, d time.Duration) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	reg.routers[projectID].lastActive = time.Now().Add(-d)
}

// TestRegistryEvictsIdleRouterWithNoConnections is ISS-04's core case: a
// project nobody is connected to, past the idle grace period, is dropped
// from the cache -- "open" no longer means "opened once, cached forever."
func TestRegistryEvictsIdleRouterWithNoConnections(t *testing.T) {
	reg := newFakeRegistry(EvictionConfig{IdleTimeout: time.Minute})

	c := &ws.Conn{ProjectID: "p1"}
	reg.HandleConnect(c)
	reg.HandleClose(c)
	if !resident(reg, "p1") {
		t.Fatal("p1 should be cached immediately after connect+close")
	}

	age(reg, "p1", time.Hour)

	// Any routerFor call sweeps the whole registry, not just the project it
	// was called for.
	if _, err := reg.routerFor(context.Background(), "p2"); err != nil {
		t.Fatalf("routerFor p2: %v", err)
	}

	if resident(reg, "p1") {
		t.Error("p1 should have been evicted: idle past the timeout with no active connection")
	}
}

// TestRegistryNeverEvictsRouterWithActiveConnection is the safety invariant
// idle eviction depends on: evicting a project with connCount > 0 would
// silently drop every message its live *ws.Conn sends afterward, since
// HandleMessage/HandleClose look the router up by project ID and do
// nothing on a cache miss.
func TestRegistryNeverEvictsRouterWithActiveConnection(t *testing.T) {
	reg := newFakeRegistry(EvictionConfig{IdleTimeout: time.Minute})

	c := &ws.Conn{ProjectID: "p1"}
	reg.HandleConnect(c) // never closed: connCount stays 1

	age(reg, "p1", 24*time.Hour)

	if _, err := reg.routerFor(context.Background(), "p2"); err != nil {
		t.Fatalf("routerFor p2: %v", err)
	}

	if !resident(reg, "p1") {
		t.Error("p1 must not be evicted while it has an active connection, no matter how idle lastActive looks")
	}
}

// TestRegistryHandleCloseDecrementsConnCount confirms connCount round-trips
// through connect/close so a project becomes idle-eligible again once its
// last connection actually closes (not stuck open forever after the first
// HandleConnect).
func TestRegistryHandleCloseDecrementsConnCount(t *testing.T) {
	reg := newFakeRegistry(EvictionConfig{IdleTimeout: time.Minute})

	c := &ws.Conn{ProjectID: "p1"}
	reg.HandleConnect(c)

	reg.mu.Lock()
	connCount := reg.routers["p1"].connCount
	reg.mu.Unlock()
	if connCount != 1 {
		t.Fatalf("connCount after HandleConnect = %d, want 1", connCount)
	}

	reg.HandleClose(c)

	reg.mu.Lock()
	connCount = reg.routers["p1"].connCount
	reg.mu.Unlock()
	if connCount != 0 {
		t.Fatalf("connCount after HandleClose = %d, want 0", connCount)
	}

	age(reg, "p1", time.Hour)
	if _, err := reg.routerFor(context.Background(), "p2"); err != nil {
		t.Fatalf("routerFor p2: %v", err)
	}
	if resident(reg, "p1") {
		t.Error("p1 should be evictable once connCount returns to 0")
	}
}

// TestRegistryMaxResidentBackstopEvictsOldestIdleFirst is ISS-04's second
// mechanism: even with idle eviction disabled (or not yet due), a registry
// that's grown past maxResident sheds its least-recently-active idle
// entries, oldest first, and never touches an actively-connected one.
func TestRegistryMaxResidentBackstopEvictsOldestIdleFirst(t *testing.T) {
	reg := newFakeRegistry(EvictionConfig{MaxResidentSessions: 2}) // IdleTimeout: 0 disables idle eviction

	for _, id := range []string{"p1", "p2", "p3"} {
		c := &ws.Conn{ProjectID: id}
		reg.HandleConnect(c)
		reg.HandleClose(c)
	}
	age(reg, "p1", 3*time.Hour) // oldest
	age(reg, "p2", 2*time.Hour)
	age(reg, "p3", 1*time.Hour) // newest of the three

	// p4's own load call happens after evictLocked runs (see
	// evictOldestIdleLocked's doc comment on the soft-cap timing), so this
	// trims the pre-insertion count (3) down to maxResident (2) -- evicting
	// only p1, the single oldest -- before p4 is added.
	if _, err := reg.routerFor(context.Background(), "p4"); err != nil {
		t.Fatalf("routerFor p4: %v", err)
	}

	if resident(reg, "p1") {
		t.Error("p1 (oldest idle) should have been evicted by the maxResident backstop")
	}
	if !resident(reg, "p2") || !resident(reg, "p3") || !resident(reg, "p4") {
		t.Error("p2, p3, p4 should all remain resident")
	}
}

// TestRegistryMaxResidentBackstopNeverEvictsActiveConnection confirms the
// backstop respects the same connCount==0 safety invariant idle eviction
// does: an actively-connected project is never evicted to enforce the cap,
// even when it's the oldest entry and the registry is over the limit.
func TestRegistryMaxResidentBackstopNeverEvictsActiveConnection(t *testing.T) {
	reg := newFakeRegistry(EvictionConfig{MaxResidentSessions: 1})

	active := &ws.Conn{ProjectID: "active"}
	reg.HandleConnect(active) // connCount stays 1: never closed
	age(reg, "active", 3*time.Hour)

	idle := &ws.Conn{ProjectID: "idle"}
	reg.HandleConnect(idle)
	reg.HandleClose(idle)
	age(reg, "idle", time.Hour)

	if _, err := reg.routerFor(context.Background(), "third"); err != nil {
		t.Fatalf("routerFor third: %v", err)
	}

	if !resident(reg, "active") {
		t.Error("actively-connected project must never be evicted by the maxResident backstop")
	}
}
