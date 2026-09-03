package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// degradedZoneTestBoard is a synthetic-but-content-unique board (see
// testBoard's own doc comment for why the nonce matters) with one real via
// small enough (0.45mm size / 0.225mm radius) that the frontend's own
// default zone settings (thermal_bridge_width 0.4mm) cannot fit 4 thermal
// spokes around it without overlapping -- the same real, frequently-hit
// degraded-fallback scenario internal/zonefill/fill_test.go and
// internal/session/create_zone_test.go already exercise directly. Good
// enough to prove the zones_degraded gate end to end; it does not need to
// be DRC-loadable the way uploadRealBoardForReadiness's board does, since
// this test never asserts on drc_clean.
func degradedZoneTestBoard(t *testing.T) string {
	t.Helper()
	return `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(footprint "R1" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001")
		(at 30 30 90)
	)
	(via (at 5 5) (size 0.45) (drill 0.2) (layers "F.Cu" "B.Cu") (net 1) (uuid "11111111-1111-4111-8111-111111111111"))
	(test_nonce "` + randomSuffix(t) + `")
)`
}

// createZoneAndAwaitAck sends one CREATE_ZONE (a same-net-1, thermal-relief
// zone over degradedZoneTestBoard's own too-small-for-spokes via) and
// returns the server-assigned zone identity from its ACK, mirroring
// createFootprintAndAwaitAck's shape.
func createZoneAndAwaitAck(t *testing.T, conn *websocket.Conn, seq, docVersion int) string {
	t.Helper()
	env := map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_ZONE",
		"parameters": map[string]any{
			"layer": "F.Cu", "net": 1, "net_name": "GND",
			"outline": []map[string]any{
				{"x": 0.0, "y": 0.0}, {"x": 10.0, "y": 0.0}, {"x": 10.0, "y": 10.0}, {"x": 0.0, "y": 10.0},
			},
			"clearance": 0.2, "min_thickness": 0.15, "thermal_gap": 0.2, "thermal_bridge_width": 0.4,
		},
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
	if ack["type"] != "ACK" || ack["action"] != "CREATE_ZONE" {
		t.Fatalf("result = %v, want ACK CREATE_ZONE", ack)
	}
	uuid, _ := ack["target_uuid"].(string)
	if uuid == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
	return uuid
}

// TestManufacturingReadinessZonesDegraded is Fix 4's (ISS-02) end-to-end
// proof: a real CREATE_ZONE over WS whose fill genuinely degraded (fix 3's
// own value, persisted into session_commands.params_json by
// internal/ws/router.go's applyLocked) must make GET
// /manufacturing/readiness's new zones_degraded gate report "fail" -- the
// first actually-blocking pre-flight gate this project has (see
// ManufacturingScreen.tsx's own override-checkbox requirement).
func TestManufacturingReadinessZonesDegraded(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(degradedZoneTestBoard(t)))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	if uploadResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(uploadResp.Body)
		t.Fatalf("upload status = %d, body = %s", uploadResp.StatusCode, body)
	}
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	// Before any zone exists: zero live zones is a vacuous pass, not
	// "unknown" (matching gateZonesFilled's own 0-zones-is-fine behavior).
	preReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	preResp, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = preResp.Body.Close() }()
	var pre readinessResponse
	if err := json.NewDecoder(preResp.Body).Decode(&pre); err != nil {
		t.Fatal(err)
	}
	if pre.ZonesDegraded.Status != "pass" {
		t.Fatalf("zones_degraded.Status (no zones yet) = %q, want pass; detail = %q", pre.ZonesDegraded.Status, pre.ZonesDegraded.Detail)
	}

	conn := dialAndDrainBoardLoad(t, srv, token, upload.ID)
	zoneUUID := createZoneAndAwaitAck(t, conn, 1, 0)

	req := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("readiness status = %d, body = %s", resp.StatusCode, body)
	}
	var got readinessResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.ZonesDegraded.Status != "fail" {
		t.Fatalf("zones_degraded.Status = %q, want fail (zone %s's fill degraded); detail = %q", got.ZonesDegraded.Status, zoneUUID, got.ZonesDegraded.Detail)
	}
}

// TestManufacturingReadinessZonesDegradedUnknownForPreexistingZone confirms
// Fix 4's own disclosed limitation actually holds: a zone that came from the
// originally-uploaded .kicad_pcb file (so it has no CREATE_ZONE command-log
// row at all) makes the WHOLE zones_degraded gate report "unknown" rather
// than silently "pass" -- this project's established "never claim more
// certainty than it has" convention (matching gateRunDRC/gateRunERC's own
// "unknown" results elsewhere in this same file), not a guess in the safe
// direction that could still mislead a user into exporting a real short.
func TestManufacturingReadinessZonesDegradedUnknownForPreexistingZone(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	// realMediumBoard already has real, pre-existing zones (28 of them) with
	// no CREATE_ZONE history -- exactly the disclosed gap this test targets.
	upload := uploadRealBoardForReadiness(t, srv, token)

	req := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("readiness status = %d, body = %s", resp.StatusCode, body)
	}
	var got readinessResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.ZonesDegraded.Status != "unknown" {
		t.Fatalf("zones_degraded.Status = %q, want unknown (medium.kicad_pcb's real zones predate CREATE_ZONE tracking); detail = %q",
			got.ZonesDegraded.Status, got.ZonesDegraded.Detail)
	}
}
