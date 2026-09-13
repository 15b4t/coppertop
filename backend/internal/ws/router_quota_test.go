package ws

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// TestApplyLockedIncrementsCommandRowsUsed is ISS-10's regression test:
// SessionRouter.applyLocked must bump the owning account's
// command_rows_used (migration 0010_command_rows_quota.sql) by exactly one
// per successfully logged mutation, the same way cmd/server's
// ProjectRegistry.routerFor wires AccountID/Quota onto a real router. This
// exercises the real path (a WS envelope through HandleEnvelope, a real
// session_commands append, a real accounts row), not just that the
// migration applies.
func TestApplyLockedIncrementsCommandRowsUsed(t *testing.T) {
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

	var accountID string
	testEmail := fmt.Sprintf("quota-router-test-%d@example.com", time.Now().UnixNano())
	err = pool.QueryRow(ctx, `
		INSERT INTO accounts (email, password_hash)
		VALUES ($1, 'unusable')
		RETURNING id
	`, testEmail).Scan(&accountID)
	if err != nil {
		t.Fatalf("insert test account: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, accountID)
	})

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator, account_id)
		VALUES ('quota-router-test', 'file:///dev/null', '20241229', 'pcbnew', $1)
		RETURNING id
	`, accountID).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	board := `(kicad_pcb (footprint "R1" (layer "F.Cu") (uuid "` + routerTestUUID + `") (at 10 20 90)))`
	doc, err := kicad.ParseAsPCB(ctx, board)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	quota := store.NewQuotaStore(pool)
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), 30*time.Second)
	router.AccountID = accountID
	router.Quota = quota

	before, err := quota.GetUsage(ctx, accountID)
	if err != nil {
		t.Fatalf("GetUsage before: %v", err)
	}
	if before.CommandRowsUsed != 0 {
		t.Fatalf("CommandRowsUsed before any mutation = %d, want 0", before.CommandRowsUsed)
	}

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	sendEnvelope(t, writer, flipEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" {
		t.Fatalf("frame type = %v, want ACK", ack["type"])
	}

	after, err := quota.GetUsage(ctx, accountID)
	if err != nil {
		t.Fatalf("GetUsage after: %v", err)
	}
	if after.CommandRowsUsed != 1 {
		t.Errorf("CommandRowsUsed after one mutation = %d, want 1", after.CommandRowsUsed)
	}

	// A second mutation (UNDO, which also logs a row via applyLocked)
	// increments again, proving this isn't a one-shot fluke of Attach or
	// BOARD_LOAD.
	sendEnvelope(t, writer, map[string]any{"seq": 2, "doc_version": 1, "action": "UNDO", "parameters": map[string]any{}})
	undoAck := readFrame(t, writer)
	if undoAck["type"] != "ACK" {
		t.Fatalf("undo frame type = %v, want ACK", undoAck["type"])
	}

	final, err := quota.GetUsage(ctx, accountID)
	if err != nil {
		t.Fatalf("GetUsage final: %v", err)
	}
	if final.CommandRowsUsed != 2 {
		t.Errorf("CommandRowsUsed after two mutations = %d, want 2", final.CommandRowsUsed)
	}
}
