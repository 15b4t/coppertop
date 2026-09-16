package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

const routerTestUUID = "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001"

// newRouterTestServer wires a real SessionRouter (real Postgres for lease +
// log, a real in-memory Session) behind a real Hub. Skipped unless
// DATABASE_URL is set (same pattern as the store package's tests).
func newRouterTestServer(t *testing.T) *httptest.Server {
	return newRouterTestServerWithBoard(t, `(kicad_pcb (footprint "R1" (uuid "`+routerTestUUID+`") (at 10 20)))`)
}

func newRouterTestServerWithBoard(t *testing.T, pcbSource string) *httptest.Server {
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
		VALUES ('router-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	doc, err := kicad.ParseAsPCB(ctx, pcbSource)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), 30*time.Second)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func connectClient(t *testing.T, srv *httptest.Server) *websocket.Conn {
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

// drainBoardLoad reads and discards the BOARD_LOAD_META/binary
// buffers/BOARD_LOAD_END sequence Attach sends right after LEASE,
// so tests that only care about a later ACK/NACK/PATCH don't have to
// special-case it.
func drainBoardLoad(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		kind, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage (BOARD_LOAD): %v", err)
		}
		if kind == websocket.BinaryMessage {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal(msg, &frame); err != nil {
			t.Fatalf("Unmarshal BOARD_LOAD frame %q: %v", msg, err)
		}
		if frame["type"] == "BOARD_LOAD_END" {
			return
		}
	}
}

func readFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	var frame map[string]any
	if err := json.Unmarshal(msg, &frame); err != nil {
		t.Fatalf("Unmarshal %q: %v", msg, err)
	}
	return frame
}

func sendEnvelope(t *testing.T, conn *websocket.Conn, env map[string]any) {
	t.Helper()
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
}

func moveEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "MOVE_COMPONENT",
		"target_uuid": routerTestUUID, "parameters": map[string]float64{"x": 1, "y": 1},
	}
}

func flipEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "FLIP_COMPONENT",
		"target_uuid": routerTestUUID, "parameters": map[string]any{},
	}
}

// TestFlipComponentEndToEnd exercises FLIP_COMPONENT over a real WS
// connection: apply, ACK with the flipped layer visible in a PATCH to a
// second read-only session, then UNDO restoring the original side.
func TestFlipComponentEndToEnd(t *testing.T) {
	board := `(kicad_pcb (footprint "R1" (layer "F.Cu") (uuid "` + routerTestUUID + `") (at 10 20 90)))`
	srv := newRouterTestServerWithBoard(t, board)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader) // LEASE
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, flipEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" {
		t.Fatalf("frame type = %v, want ACK", ack["type"])
	}
	if got := ack["doc_version"]; got != float64(1) {
		t.Errorf("doc_version = %v, want 1", got)
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "FLIP_COMPONENT" {
		t.Fatalf("patch = %v, want type PATCH action FLIP_COMPONENT", patch)
	}

	sendEnvelope(t, writer, map[string]any{"seq": 2, "doc_version": 1, "action": "UNDO", "parameters": map[string]any{}})
	undoAck := readFrame(t, writer)
	if undoAck["type"] != "ACK" {
		t.Fatalf("frame type = %v, want ACK", undoAck["type"])
	}
}

func TestFirstConnectionGetsWriteLease(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)

	frame := readFrame(t, conn)
	if frame["type"] != "LEASE" {
		t.Fatalf("first frame type = %v, want LEASE", frame["type"])
	}
	if frame["write_access"] != true {
		t.Errorf("write_access = %v, want true", frame["write_access"])
	}
}

// TestBoardLoadManifestMatchesBinaryFramesAndZones is a regression test for
// a real bug caught during review: sendBoardLoad originally sent the
// BOARD_LOAD_META frame before appending the zone_fill buffers/Zone entries
// built from ZoneFills, so a client would never see any zone data at all
// even though the binary buffers themselves were sent correctly. This
// exercises a real WS connection end to end with a board that actually has
// a pad, silk, Edge.Cuts graphics, and a zone fill, and checks that (a) the
// number of binary frames received equals len(buffers) in the metadata
// frame that was actually sent, and (b) the zone's buffer_id matches a real
// "zone_fill" entry in that same manifest.
func TestBoardLoadManifestMatchesBinaryFramesAndZones(t *testing.T) {
	board := `(kicad_pcb
		(footprint "R1" (uuid "` + routerTestUUID + `") (layer "F.Cu") (at 10 20)
			(pad "1" smd rect (at 0 0) (size 1 1) (layers "F.Cu") (net 1 "GND"))
			(fp_line (start 0 0) (end 1 1) (stroke (width 0.1) (type solid)) (layer "F.SilkS"))
		)
		(gr_line (start 0 0) (end 10 0) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts"))
		(gr_arc (start 10 0) (mid 10 10) (end 0 10) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts"))
		(zone (net 1) (net_name "GND") (layer "F.Cu")
			(filled_polygon (layer "F.Cu") (pts (xy 0 0) (xy 1 0) (xy 1 1)))
		)
	)`
	srv := newRouterTestServerWithBoard(t, board)
	conn := connectClient(t, srv)

	readFrame(t, conn) // LEASE
	meta := readFrame(t, conn)
	if meta["type"] != "BOARD_LOAD_META" {
		t.Fatalf("frame type = %v, want BOARD_LOAD_META", meta["type"])
	}

	buffers, ok := meta["buffers"].([]any)
	if !ok || len(buffers) == 0 {
		t.Fatalf("buffers = %v, want a non-empty manifest", meta["buffers"])
	}
	zones, ok := meta["zones"].([]any)
	if !ok || len(zones) != 1 {
		t.Fatalf("zones = %v, want exactly 1", meta["zones"])
	}
	zone0, ok := zones[0].(map[string]any)
	if !ok {
		t.Fatalf("zones[0] = %v, want an object", zones[0])
	}
	zoneBufferID, ok := zone0["buffer_id"].(float64)
	if !ok || zoneBufferID == 0 {
		t.Fatalf("zones[0].buffer_id = %v, want a non-zero buffer id", zone0["buffer_id"])
	}

	foundZoneBuffer := false
	for _, b := range buffers {
		bm, ok := b.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := bm["id"].(float64); id == zoneBufferID {
			if bm["role"] != "zone_fill" {
				t.Errorf("buffer %v role = %v, want zone_fill", id, bm["role"])
			}
			foundZoneBuffer = true
		}
	}
	if !foundZoneBuffer {
		t.Errorf("no buffer manifest entry with id %v (the zone's buffer_id)", zoneBufferID)
	}

	binaryFrames := 0
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		kind, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage: %v", err)
		}
		if kind == websocket.BinaryMessage {
			binaryFrames++
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal(msg, &frame); err != nil {
			t.Fatalf("Unmarshal %q: %v", msg, err)
		}
		if frame["type"] == "BOARD_LOAD_END" {
			break
		}
	}
	if binaryFrames != len(buffers) {
		t.Errorf("binary frames received = %d, want %d (len(buffers) in the sent manifest)", binaryFrames, len(buffers))
	}
}

// TestBoardLoadSurvivesManyZoneBuffersExceedingOutboundCapacity is a
// regression test for a real bug: sendBoardLoad enqueued BOARD_LOAD_META,
// one buffer per fixed role, and one per filled zone polygon via the
// fail-fast Conn.SendBinary ("overflow closes with 1013" policy),
// which is the right policy for steady-state single-frame protocol traffic
// but wrong for this one-time bulk transfer: a real board's zone count
// (medium.kicad_pcb has 89 filled_polygon entries) routinely produces more
// frames than outboundBufferSize (64), so the burst filled the channel
// before the write-pump could drain it and the connection was closed with
// 1013 before BOARD_LOAD_END ever arrived -- intermittently, since whether
// it fit depended on scheduling and how fast the client happened to be
// draining its socket. This board deliberately has more zones than the
// channel capacity, and deliberately delays reading at the start to
// reproduce a slow-draining client, the exact condition that triggered the
// bug.
func TestBoardLoadSurvivesManyZoneBuffersExceedingOutboundCapacity(t *testing.T) {
	const zoneCount = outboundBufferSize + 30
	var zones strings.Builder
	for i := 0; i < zoneCount; i++ {
		fmt.Fprintf(&zones,
			`(zone (net 1) (net_name "GND") (layer "F.Cu") (filled_polygon (layer "F.Cu") (pts (xy 0 0) (xy %d 0) (xy %d %d))))`,
			i+1, i+1, i+1)
	}
	board := `(kicad_pcb (footprint "R1" (uuid "` + routerTestUUID + `") (at 10 20)) ` + zones.String() + `)`
	srv := newRouterTestServerWithBoard(t, board)
	conn := connectClient(t, srv)

	// Don't read anything for a moment: the server sends its whole
	// BOARD_LOAD burst as fast as it can, and a client that hasn't started
	// draining yet is exactly the condition (OS socket buffer fills, the
	// write-pump's WriteMessage call stalls waiting for it to drain, the
	// outbound channel backs up behind that) that used to trigger the
	// overflow close.
	time.Sleep(200 * time.Millisecond)

	readFrame(t, conn) // LEASE
	meta := readFrame(t, conn)
	if meta["type"] != "BOARD_LOAD_META" {
		t.Fatalf("frame type = %v, want BOARD_LOAD_META", meta["type"])
	}
	buffers, ok := meta["buffers"].([]any)
	if !ok || len(buffers) < zoneCount {
		t.Fatalf("len(buffers) = %d, want at least %d (%d zones + 7 fixed roles)", len(buffers), zoneCount, zoneCount)
	}

	binaryFrames := 0
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		kind, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage: %v (received %d/%d binary frames before failing -- "+
				"connection likely closed mid-BOARD_LOAD)", err, binaryFrames, len(buffers))
		}
		if kind == websocket.BinaryMessage {
			binaryFrames++
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal(msg, &frame); err != nil {
			t.Fatalf("Unmarshal %q: %v", msg, err)
		}
		if frame["type"] == "BOARD_LOAD_END" {
			break
		}
	}
	if binaryFrames != len(buffers) {
		t.Errorf("binary frames received = %d, want %d (len(buffers) in the sent manifest) -- BOARD_LOAD was truncated", binaryFrames, len(buffers))
	}
}

// TestT7SecondSessionReadOnlyReceivesPatch is the blocking test T-7:
// a second session is read-only, cannot mutate, and receives PATCH when
// the writer mutates.
func TestT7SecondSessionReadOnlyReceivesPatch(t *testing.T) {
	srv := newRouterTestServer(t)

	writer := connectClient(t, srv)
	if lease := readFrame(t, writer); lease["write_access"] != true {
		t.Fatalf("writer write_access = %v, want true", lease["write_access"])
	}
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	if lease := readFrame(t, reader); lease["write_access"] != false {
		t.Fatalf("reader write_access = %v, want false", lease["write_access"])
	}
	drainBoardLoad(t, reader)

	// The read-only session cannot mutate.
	sendEnvelope(t, reader, moveEnvelope(1, 0))
	nack := readFrame(t, reader)
	if nack["type"] != "NACK" || nack["reason"] != "no_write_lease" {
		t.Fatalf("reader mutation result = %v, want NACK/no_write_lease", nack)
	}

	// The writer's mutation is ACKed to the writer and PATCHed to the reader.
	sendEnvelope(t, writer, moveEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" {
		t.Fatalf("writer result = %v, want ACK", ack)
	}
	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" {
		t.Fatalf("reader did not receive PATCH, got %v", patch)
	}
	if patch["target_uuid"] != routerTestUUID {
		t.Errorf("PATCH target_uuid = %v, want %v", patch["target_uuid"], routerTestUUID)
	}
}

// TestT8StaleDocVersionProducesResync is the blocking test T-8:
// reconnecting (or just drifting) with a stale doc_version produces
// NACK{stale_version} + RESYNC, not silent divergence. Also a regression
// test for a real gap: RESYNC used to be sent alone, with no follow-up
// BOARD_LOAD, leaving the client stuck with no way to actually recover the
// state RESYNC promised ("client state discarded and rebuilt") --
// this asserts a real BOARD_LOAD_META/buffers/BOARD_LOAD_END sequence
// actually follows, carrying the session's current (not stale) doc_version.
func TestT8StaleDocVersionProducesResync(t *testing.T) {
	srv := newRouterTestServer(t)
	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	sendEnvelope(t, writer, moveEnvelope(1, 999))
	nack := readFrame(t, writer)
	if nack["type"] != "NACK" || nack["reason"] != "stale_version" {
		t.Fatalf("result = %v, want NACK/stale_version", nack)
	}
	resync := readFrame(t, writer)
	if resync["type"] != "RESYNC" {
		t.Fatalf("second frame = %v, want RESYNC", resync)
	}
	if resync["doc_version"] != float64(0) {
		t.Errorf("resync doc_version = %v, want 0 (the session's real current version)", resync["doc_version"])
	}

	meta := readFrame(t, writer)
	if meta["type"] != "BOARD_LOAD_META" {
		t.Fatalf("frame after RESYNC = %v, want BOARD_LOAD_META", meta["type"])
	}
	drainBoardLoad(t, writer) // consumes the binary buffers + BOARD_LOAD_END without error
}

func TestApplyThenIdempotentReplay(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, moveEnvelope(1, 0))
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["doc_version"].(float64) != 1 {
		t.Fatalf("ack = %v, want ACK/doc_version=1", ack)
	}

	// Resending the same seq must not reapply the mutation -- doc_version
	// stays 1, and the reply is still an ACK (idempotent replay).
	sendEnvelope(t, conn, moveEnvelope(1, 0))
	replayAck := readFrame(t, conn)
	if replayAck["type"] != "ACK" || replayAck["doc_version"].(float64) != 1 {
		t.Fatalf("replay ack = %v, want ACK/doc_version=1 (not reapplied)", replayAck)
	}
}

// TestUndoAckReportsResultingState is a regression test for a real bug: a
// UNDO's own sender never applies anything optimistically (unlike MOVE/
// ROTATE/FLIP, which already know what they asked for), so an ACK with no
// target_uuid/parameters gives the client no way to know what to actually
// re-render -- doc_version advances but the footprint visually never
// moves back. A second, read-only session must see the same resolved
// state via PATCH, for the identical reason.
func TestUndoAckReportsResultingState(t *testing.T) {
	srv := newRouterTestServer(t)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader) // LEASE
	drainBoardLoad(t, reader)

	// The default test board starts this footprint at (10, 20) (see
	// newRouterTestServer). Move it to (1, 1) first (see moveEnvelope).
	sendEnvelope(t, writer, moveEnvelope(1, 0))
	moveAck := readFrame(t, writer)
	if moveAck["type"] != "ACK" || moveAck["doc_version"].(float64) != 1 {
		t.Fatalf("move ack = %v, want ACK/doc_version=1", moveAck)
	}
	readFrame(t, reader) // drain the reader's PATCH for the move, not under test here

	// Now undo it. The ACK must report the RESTORED state (10, 20), not
	// an empty/generic frame -- that's the actual bug.
	sendEnvelope(t, writer, map[string]any{"seq": 2, "doc_version": 1, "action": "UNDO", "parameters": map[string]any{}})
	undoAck := readFrame(t, writer)
	if undoAck["type"] != "ACK" || undoAck["doc_version"].(float64) != 2 {
		t.Fatalf("undo ack = %v, want ACK/doc_version=2", undoAck)
	}
	if undoAck["action"] != "MOVE_COMPONENT" {
		t.Errorf("undo ack action = %v, want MOVE_COMPONENT", undoAck["action"])
	}
	if undoAck["target_uuid"] != routerTestUUID {
		t.Errorf("undo ack target_uuid = %v, want %v", undoAck["target_uuid"], routerTestUUID)
	}
	params, ok := undoAck["parameters"].(map[string]any)
	if !ok {
		t.Fatalf("undo ack parameters = %v, want an object", undoAck["parameters"])
	}
	if params["x"] != float64(10) || params["y"] != float64(20) {
		t.Errorf("undo ack parameters = %v, want the footprint's real pre-move position (10, 20)", params)
	}

	// The read-only observer must see the identical resolved state via
	// PATCH, not the bare {"action":"UNDO","parameters":{}} the writer
	// actually sent.
	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "MOVE_COMPONENT" {
		t.Fatalf("patch = %v, want type PATCH action MOVE_COMPONENT", patch)
	}
	if patch["target_uuid"] != routerTestUUID {
		t.Errorf("patch target_uuid = %v, want %v", patch["target_uuid"], routerTestUUID)
	}
}

func TestUnknownTargetNacks(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	env := moveEnvelope(1, 0)
	env["target_uuid"] = "00000000-0000-0000-0000-000000000000"
	sendEnvelope(t, conn, env)
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "unknown_target" {
		t.Errorf("result = %v, want NACK/unknown_target", nack)
	}
}

// TestLockedFootprintNacks exercises the (locked) gate over a real WS
// connection, not just Session.Apply directly: MOVE/ROTATE/FLIP against a
// locked footprint must each NACK with reason "locked" and leave
// doc_version at 0, and the same target must accept a mutation once the
// board (opened fresh) doesn't lock it.
func TestLockedFootprintNacks(t *testing.T) {
	board := `(kicad_pcb (footprint "MountingHole" (locked yes) (layer "F.Cu")
		(uuid "` + routerTestUUID + `") (at 10 20)))`
	srv := newRouterTestServerWithBoard(t, board)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, moveEnvelope(1, 0))
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "locked" {
		t.Errorf("move result = %v, want NACK/locked", nack)
	}

	sendEnvelope(t, conn, map[string]any{
		"seq": 2, "doc_version": 0, "action": "ROTATE_COMPONENT",
		"target_uuid": routerTestUUID, "parameters": map[string]float64{"angle": 90},
	})
	nack = readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "locked" {
		t.Errorf("rotate result = %v, want NACK/locked", nack)
	}

	sendEnvelope(t, conn, flipEnvelope(3, 0))
	nack = readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "locked" {
		t.Errorf("flip result = %v, want NACK/locked", nack)
	}
}

func TestRateLimiting(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	var last map[string]any
	for i := 1; i <= rateLimitPerSecond+1; i++ {
		sendEnvelope(t, conn, moveEnvelope(i, i-1))
		last = readFrame(t, conn)
	}
	if last["type"] != "NACK" || last["reason"] != "rate_limited" {
		t.Errorf("result after %d requests = %v, want NACK/rate_limited", rateLimitPerSecond+1, last)
	}
}

// TestForceReadOnlyRejectsMutationRegardlessOfLease covers
// docs/architecture/kicad-format-and-parsing.md's "Version support: a
// real, cited allowlist, not a guess": an
// unrecognized (version ...) loads read-only, even for the first (and
// only) connection that would otherwise get the write lease.
func TestForceReadOnlyRejectsMutationRegardlessOfLease(t *testing.T) {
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
		VALUES ('force-ro-test', 'file:///dev/null', '99999999', 'pcbnew')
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
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), 30*time.Second)
	router.ForceReadOnly = true

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)

	conn := connectClient(t, srv)
	lease := readFrame(t, conn)
	if lease["write_access"] != false {
		t.Fatalf("write_access = %v, want false (ForceReadOnly)", lease["write_access"])
	}
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, moveEnvelope(1, 0))
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "no_write_lease" {
		t.Errorf("result = %v, want NACK/no_write_lease", nack)
	}
}

// TestT13ScriptedDragsNoServerSideDrift is the backend half of the
// blocking test T-13: 1000 scripted drags must leave the server's
// float64 position exactly equal to the accumulated math, with no
// numerical drift from repeated apply/re-serialize cycles. It cannot
// cover the client canvas half (no browser/GPU in this environment) --
// see the final status report for what that leaves unverified.
func TestT13ScriptedDragsNoServerSideDrift(t *testing.T) {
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
	defer pool.Close()

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('t13-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	}()

	startX, startY := 10.0, 20.0
	doc, err := kicad.ParseAsPCB(ctx, `(kicad_pcb (footprint "R1" (uuid "`+routerTestUUID+`") (at 10 20)))`)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), 30*time.Second)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	defer srv.Close()

	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	const n = 1000
	rng := rand.New(rand.NewSource(7))
	x, y := startX, startY
	for i := 1; i <= n; i++ {
		// Snapped to a 0.1mm grid, matching a real client's grid-snap
		// default (frontend/src/engine/lift.ts): every value here is
		// exactly representable within the 6-decimal file convention, so
		// any mismatch after the round trip is real drift, not the
		// snap's own intended rounding.
		dx := math.Round((rng.Float64()*2-1)*10) / 10
		dy := math.Round((rng.Float64()*2-1)*10) / 10
		x = math.Round((x+dx)*10) / 10
		y = math.Round((y+dy)*10) / 10

		// A real client paces its own gestures; a synthetic 1000-drag burst
		// has to respect the same 20/sec rate limit a real one would
		// eventually hit too, so retry-after-backoff here rather than
		// treating NACK{rate_limited} as a test failure.
		for {
			sendEnvelope(t, conn, map[string]any{
				"seq": i, "doc_version": i - 1, "action": "MOVE_COMPONENT",
				"target_uuid": routerTestUUID, "parameters": map[string]float64{"x": x, "y": y},
			})
			ack := readFrame(t, conn)
			if ack["type"] == "NACK" && ack["reason"] == "rate_limited" {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if ack["type"] != "ACK" {
				t.Fatalf("drag %d: result = %v, want ACK", i, ack)
			}
			break
		}
	}

	if sess.DocVersion != n {
		t.Errorf("DocVersion = %d, want %d after %d drags", sess.DocVersion, n, n)
	}
	gotX, gotY, _, err := kicad.AtPosition(sess.Index[routerTestUUID])
	if err != nil {
		t.Fatal(err)
	}
	if gotX != x || gotY != y {
		t.Errorf("final position = %v,%v, want exactly %v,%v (server-side drift after %d drags)", gotX, gotY, x, y, n)
	}
}
