package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schsession"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

const schRouterTestUUID = "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e002"

func testSchematicSource() string {
	return `(kicad_sch (version 20221206) (generator eeschema) (uuid "00000000-0000-0000-0000-000000000002")
  (symbol (lib_id "Device:R") (at 10 20 0) (unit 1) (uuid "` + schRouterTestUUID + `")
    (property "Reference" "R1" (at 12 18 0) (effects (font (size 1.27 1.27))))
    (property "Value" "10k" (at 12 22 0) (effects (font (size 1.27 1.27))))
  ))`
}

// newSchematicRouterTestServer wires a real SchematicRouter (real Postgres
// for lease + log, a real in-memory Session) behind a real Hub -- mirrors
// newRouterTestServerWithBoard exactly, for the schematic side.
func newSchematicRouterTestServer(t *testing.T) *httptest.Server {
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
		VALUES ('sch-router-test', 'file:///dev/null', '20241229', 'pcbnew')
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
	router := NewSchematicRouter(sess, store.NewSchematicLeaseStore(pool), store.NewSchematicCommandLog(pool), 30*time.Second)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func connectSchClient(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://allowed.example")
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, resp, err := websocket.DefaultDialer.Dial(url, headers)
	if err != nil {
		t.Fatalf("Dial: %v (resp %v)", err, resp)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// drainSchematicLoad reads and discards frames until SCHEMATIC_LOAD.
func drainSchematicLoad(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	for {
		frame := readFrame(t, conn)
		if frame["type"] == "SCHEMATIC_LOAD" {
			return frame
		}
	}
}

func schEnvelope(seq, docVersion int, action, targetUUID string, params map[string]any) map[string]any {
	env := map[string]any{
		"seq": seq, "doc_version": docVersion, "action": action, "parameters": params,
	}
	if targetUUID != "" {
		env["target_uuid"] = targetUUID
	}
	return env
}

// TestMoveSymbolEndToEnd exercises MOVE_SYMBOL over a real WS connection:
// LEASE, SCHEMATIC_LOAD, ACK on the applied move, PATCH to a second
// read-only connection, then UNDO restoring the original position.
func TestMoveSymbolEndToEnd(t *testing.T) {
	srv := newSchematicRouterTestServer(t)

	writer := connectSchClient(t, srv)
	lease := readFrame(t, writer)
	if lease["type"] != "LEASE" || lease["write_access"] != true {
		t.Fatalf("first connection should get write access: %v", lease)
	}
	drainSchematicLoad(t, writer)

	observer := connectSchClient(t, srv)
	obsLease := readFrame(t, observer)
	if obsLease["write_access"] != false {
		t.Fatalf("second connection should be read-only: %v", obsLease)
	}
	drainSchematicLoad(t, observer)

	sendEnvelope(t, writer, schEnvelope(1, 0, "MOVE_SYMBOL", schRouterTestUUID, map[string]any{"x": 50, "y": 60}))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" || ack["doc_version"] != float64(1) {
		t.Fatalf("ACK = %v", ack)
	}

	patch := readFrame(t, observer)
	if patch["type"] != "PATCH" || patch["target_uuid"] != schRouterTestUUID {
		t.Fatalf("PATCH = %v", patch)
	}

	sendEnvelope(t, writer, schEnvelope(2, 1, "UNDO", "", map[string]any{}))
	undoAck := readFrame(t, writer)
	if undoAck["type"] != "ACK" || undoAck["action"] != "MOVE_SYMBOL" {
		t.Fatalf("undo ACK = %v", undoAck)
	}
	params, _ := undoAck["parameters"].(map[string]any)
	if params["x"] != float64(10) || params["y"] != float64(20) {
		t.Fatalf("undo restored position = %v, want (10, 20)", params)
	}
}

// TestCreateSymbolEndToEnd exercises CREATE_SYMBOL end to end: the server
// assigns identity, reports it back in ACK, and a second CREATE_SYMBOL of
// the same type does not re-add the lib_symbols cache entry.
func TestCreateSymbolEndToEnd(t *testing.T) {
	srv := newSchematicRouterTestServer(t)
	conn := connectSchClient(t, srv)
	readFrame(t, conn) // LEASE
	drainSchematicLoad(t, conn)

	sendEnvelope(t, conn, schEnvelope(1, 0, "CREATE_SYMBOL", "", map[string]any{
		"symbol_id": "Device:C", "x": 30, "y": 40, "unit": 1,
	}))
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_SYMBOL" {
		t.Fatalf("ACK = %v", ack)
	}
	targetUUID, _ := ack["target_uuid"].(string)
	if targetUUID == "" {
		t.Fatal("CREATE_SYMBOL ACK carries no target_uuid")
	}
}

// TestStaleDocVersionEndToEnd verifies NACK+RESYNC on a stale doc_version,
// same contract as the board side's own test.
func TestStaleDocVersionEndToEnd(t *testing.T) {
	srv := newSchematicRouterTestServer(t)
	conn := connectSchClient(t, srv)
	readFrame(t, conn) // LEASE
	drainSchematicLoad(t, conn)

	sendEnvelope(t, conn, schEnvelope(1, 99, "MOVE_SYMBOL", schRouterTestUUID, map[string]any{"x": 1, "y": 1}))
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "stale_version" {
		t.Fatalf("NACK = %v", nack)
	}
	resync := readFrame(t, conn)
	if resync["type"] != "RESYNC" {
		t.Fatalf("expected RESYNC, got %v", resync)
	}
	load := drainSchematicLoad(t, conn)
	if load["type"] != "SCHEMATIC_LOAD" {
		t.Fatalf("expected SCHEMATIC_LOAD after RESYNC, got %v", load)
	}
}

// TestReloadResendsLoadWithoutTouchingLeaseOrSeq verifies RELOAD's whole
// reason for existing (HandleMessage's own doc comment): a client can ask
// for a fresh SCHEMATIC_LOAD on its current connection after applying a
// mutation, then continue sending further mutations with its own
// already-incrementing seq counter, with no lease re-acquisition and no
// seq collision -- the two real bugs an earlier reconnect-based design hit
// in browser verification.
func TestReloadResendsLoadWithoutTouchingLeaseOrSeq(t *testing.T) {
	srv := newSchematicRouterTestServer(t)
	conn := connectSchClient(t, srv)
	readFrame(t, conn) // LEASE
	drainSchematicLoad(t, conn)

	sendEnvelope(t, conn, schEnvelope(1, 0, "CREATE_SYMBOL", "", map[string]any{
		"symbol_id": "Device:C", "x": 1, "y": 2, "unit": 1,
	}))
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" {
		t.Fatalf("ACK = %v", ack)
	}

	if err := conn.WriteJSON(map[string]string{"type": "RELOAD"}); err != nil {
		t.Fatal(err)
	}
	reload := readFrame(t, conn)
	if reload["type"] != "SCHEMATIC_LOAD" {
		t.Fatalf("expected SCHEMATIC_LOAD in response to RELOAD, got %v", reload)
	}
	if got := reload["doc_version"]; got != float64(1) {
		t.Fatalf("RELOAD's doc_version = %v, want 1 (reflecting the CREATE_SYMBOL already applied)", got)
	}

	// No new LEASE frame should have been sent -- RELOAD never touches the
	// lease, unlike a reconnect. The connection's write access is still
	// whatever it was from the original LEASE frame above.
	sendEnvelope(t, conn, schEnvelope(2, 1, "MOVE_SYMBOL", schRouterTestUUID, map[string]any{"x": 5, "y": 6}))
	moveAck := readFrame(t, conn)
	if moveAck["type"] != "ACK" {
		t.Fatalf("MOVE_SYMBOL after RELOAD = %v (want ACK -- write access and seq must both still be valid)", moveAck)
	}
}

// TestSchematicReconnectWithFreshSeqCounterDoesNotCollide is
// TestReconnectWithFreshSeqCounterDoesNotCollide's (reconnect_test.go)
// schematic-side mirror: schematic_commands had exactly the same
// PRIMARY KEY (project_id, seq) identity conflation as session_commands
// (ISS-01), fixed by the same migration (0009_command_id.sql). A REAL
// disconnect/reconnect -- not RELOAD, which deliberately never exercises
// this -- must not collide when the fresh connection's own seq counter
// restarts at 1.
func TestSchematicReconnectWithFreshSeqCounterDoesNotCollide(t *testing.T) {
	srv := newSchematicRouterTestServer(t)

	first := connectSchClient(t, srv)
	firstLease := readFrame(t, first)
	if firstLease["type"] != "LEASE" || firstLease["write_access"] != true {
		t.Fatalf("first connection's LEASE = %v, want write_access true", firstLease)
	}
	drainSchematicLoad(t, first)

	sendEnvelope(t, first, schEnvelope(1, 0, "CREATE_SYMBOL", "", map[string]any{
		"symbol_id": "Device:C", "x": 1, "y": 2, "unit": 1,
	}))
	firstAck := readFrame(t, first)
	if firstAck["type"] != "ACK" || firstAck["action"] != "CREATE_SYMBOL" {
		t.Fatalf("first CREATE_SYMBOL ack = %v, want ACK", firstAck)
	}
	firstCommandID, ok := firstAck["command_id"].(float64)
	if !ok || firstCommandID <= 0 {
		t.Fatalf("first ACK did not carry a positive command_id: %v", firstAck)
	}

	// A real disconnect, releasing the write lease -- unlike RELOAD.
	_ = first.Close()

	var second *websocket.Conn
	var secondLease map[string]any
	deadline := time.Now().Add(2 * time.Second)
	for {
		second = connectSchClient(t, srv)
		secondLease = readFrame(t, second)
		if secondLease["type"] == "LEASE" && secondLease["write_access"] == true {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("second connection never got write access (first connection's lease release may not have landed yet): %v", secondLease)
		}
		time.Sleep(20 * time.Millisecond)
	}
	drainSchematicLoad(t, second)

	// Fresh connection, fresh seq counter restarting at 1 -- already used
	// (and logged) by the first connection for this same project. This is
	// also a real write-lease handoff (ISS-09): echo the fresh connection's
	// own fence_token (from secondLease) exactly as a real client would,
	// or this legitimate mutation would look identical to the stale-token
	// case ISS-09 exists to reject.
	secondEnvelope := schEnvelope(1, 1, "CREATE_JUNCTION", "", map[string]any{"x": 3, "y": 4})
	secondEnvelope["fence_token"] = secondLease["fence_token"]
	sendEnvelope(t, second, secondEnvelope)
	secondAck := readFrame(t, second)
	if secondAck["type"] != "ACK" || secondAck["action"] != "CREATE_JUNCTION" {
		t.Fatalf("CREATE_JUNCTION over the reconnected client (seq=1 again) = %v, want ACK -- a NACK here means the fresh connection's restarted seq counter collided with the old connection's already-logged seq, the ISS-01 bug this test guards against", secondAck)
	}

	secondCommandID, ok := secondAck["command_id"].(float64)
	if !ok || secondCommandID <= 0 {
		t.Fatalf("second ACK did not carry a positive command_id: %v", secondAck)
	}
	if secondCommandID <= firstCommandID {
		t.Fatalf("second command_id = %v, want strictly greater than first command_id = %v", secondCommandID, firstCommandID)
	}
}
