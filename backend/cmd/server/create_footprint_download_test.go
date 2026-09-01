package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// testFootprintID is a real footprint seeded into the hosted library
// (backend/internal/footprintlib/seed/Resistor_SMD.pretty/
// R_0805_2012Metric.kicad_mod) -- not a synthetic fixture. Mirrors
// internal/ws/lifecycle_test.go's own constant of the same name/value.
const testFootprintID = "Resistor_SMD:R_0805_2012Metric"

// createFootprintAndAwaitAck sends one CREATE_FOOTPRINT and returns the
// server-assigned identity from its ACK, mirroring moveAndAwaitAck's own
// helper shape for a mutation that (unlike MOVE_COMPONENT) needs no
// pre-existing target_uuid.
func createFootprintAndAwaitAck(t *testing.T, conn *websocket.Conn, seq, docVersion int) string {
	t.Helper()
	env := map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_FOOTPRINT",
		"parameters": map[string]any{"footprint_id": testFootprintID, "x": 50.0, "y": 60.0},
	}
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, ackMsg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (ACK): %v", err)
	}
	var ack map[string]any
	if err := json.Unmarshal(ackMsg, &ack); err != nil {
		t.Fatal(err)
	}
	if ack["type"] != "ACK" {
		t.Fatalf("result = %v, want ACK", ack)
	}
	uuid, _ := ack["target_uuid"].(string)
	if uuid == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
	return uuid
}

// TestReconstructRevisionAfterCreateFootprintDownloadsCorrectly is a real,
// previously-failing regression: docs/architecture/phase_02.md's "one
// accepted, documented gap" (a footprint's sub-element/pad identities were
// regenerated randomly on every replay, not derived from anything
// recorded) silently broke reconstructRevision's byte-for-byte
// verification (handleDownload, via reconstructRevision) for exactly this
// shape -- a project containing a session-created footprint, downloading a
// revision that has since been superseded (so it's reconstructed by
// replaying session_commands, not served from a stored blob). Before the
// fix (kicad.NewDeterministicUUID), this test's final download would 500
// with "internal error" on a board that was never actually wrong. Mirrors
// TestSecondSaveSupersedesCheckpointAndRemainsDownloadable's exact
// two-mutation/two-save/download-the-superseded-one shape, substituting
// CREATE_FOOTPRINT for MOVE_COMPONENT as the differentiating mutation.
func TestReconstructRevisionAfterCreateFootprintDownloadsCorrectly(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
	resp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	conn := dialAndDrainBoardLoad(t, srv, token, upload.ID)
	createFootprintAndAwaitAck(t, conn, 1, 0)

	save1Req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
	save1Resp, err := http.DefaultClient.Do(save1Req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = save1Resp.Body.Close() }()
	if save1Resp.StatusCode != http.StatusOK {
		t.Fatalf("save 1 status = %d", save1Resp.StatusCode)
	}
	// Downloadable immediately, from the just-written checkpoint blob --
	// this alone would not have caught the bug (see the comment above).
	download1 := downloadRevision(t, srv, token, upload.ID, 1)

	moveAndAwaitAck(t, conn, 2, 1, 77, 88)

	save2Req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
	save2Resp, err := http.DefaultClient.Do(save2Req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = save2Resp.Body.Close() }()
	if save2Resp.StatusCode != http.StatusOK {
		t.Fatalf("save 2 status = %d", save2Resp.StatusCode)
	}

	// Revision 1's checkpoint blob was just released by save 2 (architecture
	// Δ2's supersession); this download now goes through
	// reconstructRevision (replay session_commands + hash-verify), which is
	// exactly the path the fixed bug lived in.
	download1Again := downloadRevision(t, srv, token, upload.ID, 1)
	if download1Again != download1 {
		t.Errorf("revision 1 download after supersession:\n  want: %q\n  got:  %q", download1, download1Again)
	}
}
