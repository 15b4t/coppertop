package ws

import (
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestReconnectWithFreshSeqCounterDoesNotCollide is the real regression
// ISS-01 fixes: session_commands used to be PRIMARY KEY (project_id, seq),
// where seq is a per-*connection*, client-assigned, in-memory counter
// (frontend/src/engine/protocol.ts's ProtocolClient.seq) that restarts at 1
// on every fresh connection -- unlike RELOAD (reload_test.go), which
// deliberately never reconnects and so never exercised this, a genuine
// reconnect (the old connection actually closes; a brand-new Conn, with its
// own fresh seq counter, attaches afterward) used to be able to send
// seq=1 again and collide with the Postgres primary key against the seq=1
// row the *original* connection had already logged for this project --
// surfacing to the client as NACK{invalid_params} carrying a raw Postgres
// unique-violation detail, not any of the closed-set NackReason values this
// failure actually deserves. Migration 0009_command_id.sql fixes the root
// cause: session_commands' real identity is now the server-assigned
// command_id, and seq carries no DB-level uniqueness constraint at all any
// more, so a restarted seq counter can never collide with anything.
func TestReconnectWithFreshSeqCounterDoesNotCollide(t *testing.T) {
	srv := newRouterTestServer(t)

	// First connection: place a footprint at seq=1, doc_version=0.
	first := connectClient(t, srv)
	firstLease := readFrame(t, first)
	if firstLease["type"] != "LEASE" || firstLease["write_access"] != true {
		t.Fatalf("first connection's LEASE = %v, want write_access true", firstLease)
	}
	drainBoardLoad(t, first)

	sendEnvelope(t, first, createFootprintEnvelope(1, 0))
	firstAck := readFrame(t, first)
	if firstAck["type"] != "ACK" || firstAck["action"] != "CREATE_FOOTPRINT" {
		t.Fatalf("first CREATE_FOOTPRINT ack = %v, want ACK", firstAck)
	}
	firstCommandID, ok := firstAck["command_id"].(float64)
	if !ok || firstCommandID <= 0 {
		t.Fatalf("first ACK did not carry a positive command_id: %v", firstAck)
	}

	// A REAL disconnect -- not RELOAD -- so the write lease is actually
	// released and a second connection can take over as a fresh client
	// would after a real reconnect (page reload, dropped WS, etc).
	_ = first.Close()

	// The server's readPump learns of the close and runs HandleClose
	// (Detach -> lease Release) asynchronously in its own goroutine; give it
	// a moment to actually finish releasing the lease before the second
	// connection tries to acquire it, the same real-world race
	// TestWriteLeaseIsRenewedWhileConnectionStaysOpen's own setup avoids by
	// construction (lease_renewal_test.go) -- here it's unavoidable since
	// this test is specifically about a real close, not RELOAD.
	var second *websocket.Conn
	var secondLease map[string]any
	deadline := time.Now().Add(2 * time.Second)
	for {
		second = connectClient(t, srv)
		secondLease = readFrame(t, second)
		if secondLease["type"] == "LEASE" && secondLease["write_access"] == true {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("second connection never got write access (first connection's lease release may not have landed yet): %v", secondLease)
		}
		time.Sleep(20 * time.Millisecond)
	}
	drainBoardLoad(t, second)

	// The fresh ProtocolClient on this brand-new connection restarts its own
	// seq counter at 1 -- exactly the value already used, and already
	// logged, by the first connection for this same project. Before this
	// fix, this collided with session_commands' (project_id, seq) primary
	// key; the router surfaced that as NACK{invalid_params} with a raw
	// Postgres unique-violation detail (never NACK{no_write_lease} or
	// NACK{stale_version} -- the DB write happens strictly after both those
	// checks already passed, so failure at this point told nothing about
	// permissions or staleness).
	// The second connection is also a real write-lease handoff (ISS-09):
	// `first` was the previous holder, so the fence token has genuinely
	// advanced -- a real client caches it from its own LEASE frame
	// (secondLease, above) and echoes it on every send; do the same here
	// rather than leaving fence_token at its zero-value default, or this
	// legitimate mutation would be indistinguishable from the stale-token
	// case ISS-09 exists to reject.
	secondEnvelope := createViaEnvelope(1, 1)
	secondEnvelope["fence_token"] = secondLease["fence_token"]
	sendEnvelope(t, second, secondEnvelope)
	secondAck := readFrame(t, second)
	if secondAck["type"] != "ACK" || secondAck["action"] != "CREATE_VIA" {
		t.Fatalf("CREATE_VIA over the reconnected client (seq=1 again) = %v, want ACK -- a NACK here (especially invalid_params with a duplicate-key detail) means the fresh connection's restarted seq counter collided with the old connection's already-logged seq, exactly the ISS-01 bug this test guards against", secondAck)
	}

	secondCommandID, ok := secondAck["command_id"].(float64)
	if !ok || secondCommandID <= 0 {
		t.Fatalf("second ACK did not carry a positive command_id: %v", secondAck)
	}
	if secondCommandID <= firstCommandID {
		t.Fatalf("second command_id = %v, want strictly greater than first command_id = %v -- command_id, not seq, must be the real per-project row identity/ordering", secondCommandID, firstCommandID)
	}
}
