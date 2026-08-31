package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schsession"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// newRouterTestServerWithTTL is newRouterTestServerWithBoard's own setup,
// but with a caller-chosen (short) LeaseTTL so a renewal test doesn't have
// to sleep through a real 30s (§5.4) to prove anything.
func newRouterTestServerWithTTL(t *testing.T, ttl time.Duration) *httptest.Server {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed router test")
	}
	t.Setenv("DEV_API_KEY", "test-key")

	ctx := context.Background()
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('router-lease-renewal-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	doc, err := kicad.Parse(ctx, `(kicad_pcb (footprint "R1" (uuid "`+routerTestUUID+`") (at 10 20)))`)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), ttl)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestWriteLeaseIsRenewedWhileConnectionStaysOpen is the real regression
// this file exists for: before renewLeaseUntilClosed (Attach's own doc
// comment), a write lease was Acquired exactly once, at Attach, and never
// again -- so a real editing session left open longer than the TTL (30s in
// production, shortened here so this test doesn't have to sleep 30
// real seconds) silently looked "expired" to the lease store even though
// the original connection was still there, actively using it. A second
// connection could then successfully steal write access while the first
// connection's own cached belief that it still held the lease never
// updated -- two connections, each certain it alone could mutate the
// shared session. Verified here the way the bug actually manifests: open
// one connection, wait past the (short) TTL while it stays open, then
// attempt a second connection for the same project and confirm it is
// correctly refused write access, because the first connection's lease is
// still valid.
func TestWriteLeaseIsRenewedWhileConnectionStaysOpen(t *testing.T) {
	ttl := 300 * time.Millisecond
	srv := newRouterTestServerWithTTL(t, ttl)

	first := connectClient(t, srv)
	firstLease := readFrame(t, first)
	if firstLease["type"] != "LEASE" || firstLease["write_access"] != true {
		t.Fatalf("first connection's LEASE = %v, want write_access true", firstLease)
	}
	drainBoardLoad(t, first)

	// Outlive the TTL more than once while `first` stays open and connected
	// -- long enough for at least two renewal ticks (ttl/3 each).
	time.Sleep(ttl * 2)

	second := connectClient(t, srv)
	secondLease := readFrame(t, second)
	if secondLease["type"] != "LEASE" || secondLease["write_access"] != false {
		t.Fatalf("second connection's LEASE = %v, want write_access false (first connection's lease should still be validly renewed)", secondLease)
	}
	drainBoardLoad(t, second)
}

// newSchematicRouterTestServerWithTTL mirrors newSchematicRouterTestServer
// (schematic_router_test.go) with a caller-chosen LeaseTTL, the schematic
// counterpart of newRouterTestServerWithTTL above.
func newSchematicRouterTestServerWithTTL(t *testing.T, ttl time.Duration) *httptest.Server {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed router test")
	}
	t.Setenv("DEV_API_KEY", "test-key")

	ctx := context.Background()
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('sch-router-lease-renewal-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	doc, err := kicad.ParseAs(ctx, testSchematicSource(), kicad.RootKiCadSch)
	if err != nil {
		t.Fatal(err)
	}
	sess := schsession.New("sess-1", projectID, doc)
	router := NewSchematicRouter(sess, store.NewSchematicLeaseStore(pool), store.NewSchematicCommandLog(pool), ttl)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestSchematicWriteLeaseIsRenewedWhileConnectionStaysOpen is
// TestWriteLeaseIsRenewedWhileConnectionStaysOpen's schematic-side mirror --
// the same real bug existed on this router too (renewLeaseUntilClosed's own
// doc comment on the PCB side explains why).
func TestSchematicWriteLeaseIsRenewedWhileConnectionStaysOpen(t *testing.T) {
	ttl := 300 * time.Millisecond
	srv := newSchematicRouterTestServerWithTTL(t, ttl)

	first := connectSchClient(t, srv)
	firstLease := readFrame(t, first)
	if firstLease["type"] != "LEASE" || firstLease["write_access"] != true {
		t.Fatalf("first connection's LEASE = %v, want write_access true", firstLease)
	}
	drainSchematicLoad(t, first)

	time.Sleep(ttl * 2)

	second := connectSchClient(t, srv)
	secondLease := readFrame(t, second)
	if secondLease["type"] != "LEASE" || secondLease["write_access"] != false {
		t.Fatalf("second connection's LEASE = %v, want write_access false (first connection's lease should still be validly renewed)", secondLease)
	}
	drainSchematicLoad(t, second)
}
