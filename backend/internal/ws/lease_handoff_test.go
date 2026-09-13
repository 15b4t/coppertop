package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// TestUndoHistoryClearsOnWriteLeaseHandoff is ISS-07's real regression: the
// undo/redo stacks are session-wide, not scoped to whichever connection
// pushed each entry, so a second connection that takes over the write
// lease from a first (a real, common case: a page reload racing its own
// not-yet-closed predecessor, a second tab, or a stale connection's
// Detach/Release losing a race with a fresh Attach) must never be able to
// Undo an edit it never asked to reverse. This exercises the actual bug the
// way a user would trigger it: connection 1 applies a real mutation
// (MOVE_COMPONENT), disconnects (a clean Detach -> Release, the simplest
// real handoff trigger), connection 2 connects and is granted the write
// lease, then sends UNDO -- which must NACK (this project's existing
// "nothing to undo" behavior, session.ErrNothingToUndo ->
// NACK{invalid_params}, unchanged by this fix) rather than silently
// reversing connection 1's move.
func TestUndoHistoryClearsOnWriteLeaseHandoff(t *testing.T) {
	srv := newRouterTestServer(t)

	first := connectClient(t, srv)
	readFrame(t, first) // LEASE
	drainBoardLoad(t, first)

	sendEnvelope(t, first, moveEnvelope(1, 0))
	ack := readFrame(t, first)
	if ack["type"] != "ACK" || ack["doc_version"].(float64) != 1 {
		t.Fatalf("first connection's move ack = %v, want ACK/doc_version=1", ack)
	}

	// A clean disconnect: HandleClose -> Detach -> lease.Release. This is
	// the literal "stale connection's Detach ... losing a race with a fresh
	// Attach" scenario ISS-07 names -- Release no longer nulls out who held
	// the lease (see store.LeaseStore.Release's doc comment), so the next
	// Acquire below can still correctly attribute the handoff to this
	// connection specifically, not to "nobody."
	if err := first.Close(); err != nil {
		t.Fatalf("closing first connection: %v", err)
	}
	// Give the server's read-pump/HandleClose a moment to actually run
	// Detach before the second connection attaches -- otherwise this test
	// would be racing the server's own goroutine non-deterministically.
	time.Sleep(200 * time.Millisecond)

	second := connectClient(t, srv)
	lease := readFrame(t, second)
	if lease["type"] != "LEASE" || lease["write_access"] != true {
		t.Fatalf("second connection's LEASE = %v, want write_access true (first released on disconnect)", lease)
	}
	drainBoardLoad(t, second)

	fenceToken := 0.0
	if v, ok := lease["fence_token"].(float64); ok {
		fenceToken = v
	}
	if fenceToken == 0 {
		t.Errorf("second connection's fence_token = %v, want > 0 (a real handoff from a real, non-empty previous holder must advance it)", lease["fence_token"])
	}

	sendEnvelope(t, second, map[string]any{
		"seq": 1, "doc_version": 1, "action": "UNDO", "parameters": map[string]any{}, "fence_token": fenceToken,
	})
	nack := readFrame(t, second)
	if nack["type"] != "NACK" || nack["reason"] != "invalid_params" {
		t.Fatalf("second connection's UNDO = %v, want NACK/invalid_params (this project's existing empty-undo-stack behavior) -- "+
			"a NACK here means the undo history was correctly cleared on handoff; anything else means connection 2 could undo connection 1's mutation", nack)
	}
}

// TestSchematicUndoHistoryClearsOnWriteLeaseHandoff is
// TestUndoHistoryClearsOnWriteLeaseHandoff's schematic-side mirror -- the
// identical ISS-07 bug exists on SchematicRouter's own undo/redo stacks
// (schsession.Session), fixed the same way (Session.ClearUndoHistory called
// from SchematicRouter.Attach on a real handoff).
func TestSchematicUndoHistoryClearsOnWriteLeaseHandoff(t *testing.T) {
	srv := newSchematicRouterTestServer(t)

	first := connectSchClient(t, srv)
	readFrame(t, first) // LEASE
	drainSchematicLoad(t, first)

	sendEnvelope(t, first, schEnvelope(1, 0, "MOVE_SYMBOL", schRouterTestUUID, map[string]any{"x": 1, "y": 1}))
	ack := readFrame(t, first)
	if ack["type"] != "ACK" || ack["doc_version"].(float64) != 1 {
		t.Fatalf("first connection's move ack = %v, want ACK/doc_version=1", ack)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("closing first connection: %v", err)
	}
	time.Sleep(200 * time.Millisecond)

	second := connectSchClient(t, srv)
	lease := readFrame(t, second)
	if lease["type"] != "LEASE" || lease["write_access"] != true {
		t.Fatalf("second connection's LEASE = %v, want write_access true (first released on disconnect)", lease)
	}
	drainSchematicLoad(t, second)
	fenceToken := 0.0
	if v, ok := lease["fence_token"].(float64); ok {
		fenceToken = v
	}

	env := schEnvelope(1, 1, "UNDO", "", map[string]any{})
	env["fence_token"] = fenceToken
	sendEnvelope(t, second, env)
	nack := readFrame(t, second)
	if nack["type"] != "NACK" || nack["reason"] != "invalid_params" {
		t.Fatalf("second connection's UNDO = %v, want NACK/invalid_params -- "+
			"a NACK here means the schematic undo history was correctly cleared on handoff", nack)
	}
}

// TestStaleFenceTokenAfterHandoffNacks is ISS-09's core regression: a
// connection that cached a fence token from its own LEASE frame must be
// rejected the moment a real handoff has granted the lease (and a new
// token) to someone else, even though this connection's own cached belief
// that it still holds the lease (st.writable) hasn't been told yet -- this
// is deliberately different from reload_test.go/ISS-01's scenario (which is
// about seq/command_id replay across a reconnect), and different from
// TestWriteLeaseIsRenewedWhileConnectionStaysOpen (which proves the
// legitimate holder keeps VALID access) -- this is the illegitimate-access
// case the fencing token exists to close.
//
// The handoff itself is induced directly against the same LeaseStore row
// the router uses (rather than via a second real connection racing the
// first connection's own renewal loop, which renews every LeaseTTL/3 and so
// can never organically lose a race while the first connection stays
// open) -- exactly mirroring what a second real Attach's Acquire call would
// do to this same row, and then mirroring the same in-memory cache update
// Attach performs. This is whitebox by necessity (this test package already
// reaches into other private router/hub fields, e.g. hub_test.go's h.mu) to
// exercise applyLocked's in-memory fence check without needing a real
// second WebSocket connection to win an otherwise-unwinnable race against
// the first connection's own heartbeat.
func TestStaleFenceTokenAfterHandoffNacks(t *testing.T) {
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
		VALUES ('fence-token-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	doc, err := kicad.ParseAsPCB(ctx, `(kicad_pcb (footprint "R1" (uuid "`+routerTestUUID+`") (at 10 20)))`)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	leaseStore := store.NewLeaseStore(pool)
	router := NewSessionRouter(sess, leaseStore, store.NewCommandLog(pool), 30*time.Second)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)

	first := connectClient(t, srv)
	firstLease := readFrame(t, first)
	if firstLease["type"] != "LEASE" || firstLease["write_access"] != true {
		t.Fatalf("first connection's LEASE = %v, want write_access true", firstLease)
	}
	drainBoardLoad(t, first)
	staleToken := 0.0
	if v, ok := firstLease["fence_token"].(float64); ok {
		staleToken = v
	}

	// Force the lease to look expired without touching who held it (mirrors
	// a real dead/partitioned connection whose own renewal never got to
	// fire in time -- session_id stays `first`'s real conn ID, only
	// expires_at moves into the past) so the Acquire below can actually
	// succeed instead of correctly failing with ErrLeaseHeld against
	// `first`'s still-valid 30s lease.
	if _, err := pool.Exec(ctx, `UPDATE projects SET write_lease_expires_at = now() - interval '1 second' WHERE id = $1`, projectID); err != nil {
		t.Fatalf("forcing lease expiry: %v", err)
	}

	// A real handoff: a different session (as far as the lease row is
	// concerned) is granted the lease -- this is exactly what a second real
	// connection's Attach would do to this same row. Mirror the in-memory
	// side effect Attach performs (router.currentFenceToken update) so the
	// router's live view matches what a real second Attach would have left
	// it at, without needing a second connection to win the unwinnable race
	// against `first`'s own heartbeat renewal (LeaseTTL/3, still running).
	newInfo, previousHolder, err := leaseStore.Acquire(ctx, projectID, "attacker-session-b", 30*time.Second)
	if err != nil {
		t.Fatalf("simulated handoff Acquire: %v", err)
	}
	if previousHolder == "" {
		t.Fatalf("simulated handoff previousHolder = %q, want first connection's real conn ID (non-empty)", previousHolder)
	}
	if newInfo.FenceToken == uint64(staleToken) {
		t.Fatalf("simulated handoff FenceToken = %d, want it to differ from the stale token %v", newInfo.FenceToken, staleToken)
	}
	router.mu.Lock()
	router.currentFenceToken = newInfo.FenceToken
	router.mu.Unlock()

	// `first` still believes (st.writable) it holds the lease -- its own
	// renewal loop hasn't ticked yet and would fail once it does, but that
	// hasn't happened. A mutation sent right now, echoing its now-stale
	// cached fence_token, is exactly the "delayed/reordered network packet
	// from a session that already lost the lease" ISS-09 exists to reject.
	sendEnvelope(t, first, map[string]any{
		"seq": 1, "doc_version": 0, "action": "MOVE_COMPONENT",
		"target_uuid": routerTestUUID, "parameters": map[string]float64{"x": 99, "y": 99},
		"fence_token": staleToken,
	})
	nack := readFrame(t, first)
	if nack["type"] != "NACK" || nack["reason"] != "no_write_lease" {
		t.Fatalf("stale-fence-token mutation result = %v, want NACK/no_write_lease", nack)
	}
	if sess.DocVersion != 0 {
		t.Errorf("DocVersion = %d, want 0 (the stale mutation must not have applied)", sess.DocVersion)
	}
}
