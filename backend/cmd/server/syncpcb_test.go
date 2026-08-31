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

// syncSchEnvelope builds a schematic WS envelope the same shape
// schematic_test.go's own inline literal already uses.
func syncSchEnvelope(seq, docVersion int, action string, params map[string]any) map[string]any {
	return map[string]any{"seq": seq, "doc_version": docVersion, "action": action, "parameters": params}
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

func readSchFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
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

// TestSyncPreviewAndApply_ForwardInstantiation is Phase 3 slice 5's own
// exit-gate proof: place a real hosted-library symbol on a real corpus
// schematic, give it a real hosted-library footprint (R-LIB-7's own
// association step, which CREATE_SYMBOL doesn't set on its own -- see
// syncpcb.go's own doc comment), then confirm the sync preview correctly
// classifies it as "add," and sync apply really creates a new, real
// footprint on the board via the board's own live session (undoable,
// logged -- not a special code path).
func TestSyncPreviewAndApply_ForwardInstantiation(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	schResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = schResp.Body.Close() }()
	if schResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", schResp.StatusCode)
	}

	conn := dialAndDrainSchematicLoad(t, srv, token, upload.ID)

	// Place a resistor, then edit its Reference/Footprint to real,
	// predictable values (CREATE_SYMBOL auto-assigns a reference and never
	// sets a footprint on its own -- see structural.go's own doc comment).
	sendEnvelope(t, conn, syncSchEnvelope(1, 0, "CREATE_SYMBOL", map[string]any{
		"symbol_id": "Device:R", "x": 300, "y": 300, "unit": 1,
	}))
	createAck := readSchFrame(t, conn)
	if createAck["type"] != "ACK" {
		t.Fatalf("CREATE_SYMBOL ACK = %v", createAck)
	}
	targetUUID, _ := createAck["target_uuid"].(string)
	if targetUUID == "" {
		t.Fatal("CREATE_SYMBOL ACK carries no target_uuid")
	}

	sendEnvelope(t, conn, map[string]any{
		"seq": 2, "doc_version": 1, "action": "EDIT_OBJECT", "target_uuid": targetUUID,
		"parameters": map[string]any{"reference": "R99", "footprint": "Resistor_SMD:R_0805_2012Metric"},
	})
	editAck := readSchFrame(t, conn)
	if editAck["type"] != "ACK" {
		t.Fatalf("EDIT_OBJECT ACK = %v", editAck)
	}

	// --- Preview: R99 should classify as "add" ---
	previewReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/sync-pcb/preview", nil)
	previewResp, err := http.DefaultClient.Do(previewReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = previewResp.Body.Close() }()
	if previewResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(previewResp.Body)
		t.Fatalf("preview status = %d, body = %s", previewResp.StatusCode, body)
	}
	var preview syncDiffResponse
	if err := json.NewDecoder(previewResp.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	foundAdd := false
	for _, c := range preview.ToAdd {
		if c.Ref == "R99" {
			foundAdd = true
			if c.FootprintID != "Resistor_SMD:R_0805_2012Metric" {
				t.Errorf("R99 FootprintID = %q, want Resistor_SMD:R_0805_2012Metric", c.FootprintID)
			}
		}
	}
	if !foundAdd {
		t.Fatalf("R99 not found in preview.ToAdd: %+v", preview)
	}
	// Every other real component in Arduino_Uno.kicad_sch uses THT
	// connector footprints not in this platform's own hosted library
	// (verified directly, testdata/netlists/SOURCES.md) -- they must
	// report as unresolved, not silently vanish or crash.
	if len(preview.Unresolved) == 0 {
		t.Error("expected at least one unresolved component (Arduino_Uno's real J1-J4 connectors)")
	}

	// --- Apply: R99 should really be added to the board ---
	applyReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/sync-pcb/apply", nil)
	applyResp, err := http.DefaultClient.Do(applyReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = applyResp.Body.Close() }()
	applyBody, err := io.ReadAll(applyResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if applyResp.StatusCode != http.StatusOK {
		t.Fatalf("apply status = %d, body = %s", applyResp.StatusCode, applyBody)
	}
	// Real bug this guards, caught by a real browser session rather than
	// this decode-into-a-struct check below (Go's json.Unmarshal treats a
	// JSON null the same as an absent field for a slice -- silently nil
	// either way, no error): the raw wire response must carry skipped.
	// to_add as an empty array, not JSON null, since SyncPcbPanel.tsx reads
	// diff.to_add.length unconditionally on whatever "skipped" it's given.
	if !strings.Contains(string(applyBody), `"skipped":{"to_add":[]`) {
		t.Errorf("apply response's skipped.to_add is not a JSON array (want \"to_add\":[]) -- raw body: %s", applyBody)
	}
	var applied syncApplyResponse
	if err := json.Unmarshal(applyBody, &applied); err != nil {
		t.Fatal(err)
	}
	if len(applied.Added) != 1 || applied.Added[0] != "R99" {
		t.Fatalf("Added = %v, want [R99]", applied.Added)
	}
	if len(applied.Failed) != 0 {
		t.Errorf("Failed = %v, want empty", applied.Failed)
	}

	// --- Verify: a fresh preview no longer lists R99 as "add" (it's on
	// the board now) ---
	previewReq2 := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/sync-pcb/preview", nil)
	previewResp2, err := http.DefaultClient.Do(previewReq2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = previewResp2.Body.Close() }()
	var preview2 syncDiffResponse
	if err := json.NewDecoder(previewResp2.Body).Decode(&preview2); err != nil {
		t.Fatal(err)
	}
	for _, c := range preview2.ToAdd {
		if c.Ref == "R99" {
			t.Error("R99 still classified as to_add after a successful apply")
		}
	}
	foundPresent := false
	for _, c := range preview2.Present {
		if c.Ref == "R99" {
			foundPresent = true
		}
	}
	if !foundPresent {
		t.Error("R99 not classified as present after a successful apply")
	}
}

func TestSyncPreviewRejectsNonOwner(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	req := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/sync-pcb/preview", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("preview by non-owner status = %d, want 403", resp.StatusCode)
	}
}
