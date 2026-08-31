package ws

import "testing"

// TestReloadResendsBoardLoadWithoutTouchingLeaseOrSeq is the PCB-side
// mirror of TestReloadResendsLoadWithoutTouchingLeaseOrSeq
// (schematic_router_test.go): RELOAD's whole reason for existing
// (HandleMessage's own doc comment) is that engine.ts's own
// requestFreshBoardLoad, called after every CREATE_FOOTPRINT/CREATE_ZONE
// ACK to pick up server-computed buffer geometry, must NOT reconnect --
// disconnecting and reconnecting would hand the client a fresh
// ProtocolClient whose seq counter restarts at 1, colliding with
// session_commands' (project_id, seq) primary key against the seq the very
// mutation that triggered the reload already logged. Verified end to end
// over a real WS connection, real Postgres lease/log, real hosted footprint
// library (requires DATABASE_URL, same as every other test in this file):
// place a footprint (seq 1), RELOAD, then place a second footprint with the
// next seq (2) and confirm it's ACK'd, not NACK'd with a duplicate-key
// error -- exactly the failure a real browser session hit before RELOAD
// existed on this router.
func TestReloadResendsBoardLoadWithoutTouchingLeaseOrSeq(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, createFootprintEnvelope(1, 0))
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_FOOTPRINT" {
		t.Fatalf("first CREATE_FOOTPRINT ack = %v", ack)
	}

	sendEnvelope(t, conn, map[string]any{"type": "RELOAD"})
	drainBoardLoad(t, conn)

	// A second, unrelated command should just work over the SAME
	// connection, with the client's own seq counter continuing from where
	// it left off (2) rather than restarting at 1 -- this is the real
	// scenario RELOAD exists to make possible without a seq collision.
	sendEnvelope(t, conn, createFootprintEnvelope(2, 1))
	secondAck := readFrame(t, conn)
	if secondAck["type"] != "ACK" || secondAck["action"] != "CREATE_FOOTPRINT" {
		t.Fatalf("second CREATE_FOOTPRINT (post-RELOAD) = %v, want ACK -- a NACK here (especially invalid_params with a duplicate-key detail) means RELOAD reset something a reconnect used to reset", secondAck)
	}
}

// TestReloadDoesNotSendANewLeaseFrame confirms RELOAD is genuinely
// lease-free (unlike Attach) -- a second LEASE frame after RELOAD would
// mean this path is still doing SOME form of re-acquisition, reintroducing
// the lease-race half of the bug RELOAD was built to avoid on the
// schematic side first (schematic_router.go's own HandleMessage comment).
func TestReloadDoesNotSendANewLeaseFrame(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{"type": "RELOAD"})
	frame := readFrame(t, conn)
	if frame["type"] != "BOARD_LOAD_META" {
		t.Fatalf("first frame after RELOAD = %v, want BOARD_LOAD_META (no LEASE in between)", frame)
	}
	drainBoardLoad(t, conn)
}
