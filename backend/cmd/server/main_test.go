package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// newTestServer wires the real mux against a real Postgres (DATABASE_URL)
// and a temp-dir LocalDiskStore. Skipped unless DATABASE_URL is set.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping end-to-end server test")
	}
	t.Setenv("DEV_API_KEY", "test-key")

	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	objStore := &store.LocalDiskStore{Root: t.TempDir()}
	mux := newMux(pool, objStore, []string{"http://allowed.example"})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

const testBoard = `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(footprint "R1" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001")
		(at 10 20)
	)
)`

func authedRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-key")
	return req
}

func TestUploadThenDownloadRoundTrip(t *testing.T) {
	srv := newTestServer(t)

	uploadReq := authedRequest(t, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	resp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload status = %d, body = %s", resp.StatusCode, body)
	}

	var upload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	if upload.ID == "" {
		t.Fatal("upload response has no id")
	}
	if !upload.WriteAccess {
		t.Error("WriteAccess = false, want true for a supported KiCad 9.0 version")
	}

	saveReq := authedRequest(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
	saveResp, err := http.DefaultClient.Do(saveReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(saveResp.Body)
		t.Fatalf("save status = %d, body = %s", saveResp.StatusCode, body)
	}
	var saved map[string]any
	if err := json.NewDecoder(saveResp.Body).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	revision := int(saved["revision"].(float64))

	downloadReq := authedRequest(t, http.MethodGet,
		srv.URL+"/api/projects/"+upload.ID+"/revisions/"+strconv.Itoa(revision)+"/download", nil)
	downloadResp, err := http.DefaultClient.Do(downloadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = downloadResp.Body.Close() }()
	downloaded, err := io.ReadAll(downloadResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(downloaded) != testBoard {
		t.Errorf("downloaded revision does not match the original board:\n  want: %q\n  got:  %q", testBoard, downloaded)
	}
}

func TestUploadRejectsUnauthenticated(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Post(srv.URL+"/api/projects", "application/octet-stream", strings.NewReader(testBoard)) //nolint:noctx
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestUploadRejectsGarbage(t *testing.T) {
	srv := newTestServer(t)
	req := authedRequest(t, http.MethodPost, srv.URL+"/api/projects", strings.NewReader("not a kicad file"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestUploadThenConnectAndMutateOverWS(t *testing.T) {
	srv := newTestServer(t)

	uploadReq := authedRequest(t, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	resp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://allowed.example")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/projects/" + upload.ID
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial: %v (resp %v)", err, wsResp)
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (LEASE): %v", err)
	}
	var lease map[string]any
	if err := json.Unmarshal(msg, &lease); err != nil {
		t.Fatal(err)
	}
	if lease["type"] != "LEASE" || lease["write_access"] != true {
		t.Fatalf("first frame = %v, want LEASE/write_access=true", lease)
	}

	// Drain BOARD_LOAD_META + binary buffers + BOARD_LOAD_END (§6.1).
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		kind, m, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage (BOARD_LOAD): %v", err)
		}
		if kind == websocket.BinaryMessage {
			continue
		}
		var f map[string]any
		if err := json.Unmarshal(m, &f); err != nil {
			t.Fatal(err)
		}
		if f["type"] == "BOARD_LOAD_END" {
			break
		}
	}

	env := map[string]any{
		"seq": 1, "doc_version": 0, "action": "MOVE_COMPONENT",
		"target_uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
		"parameters":  map[string]float64{"x": 55, "y": 66},
	}
	b, _ := json.Marshal(env)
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
}

func TestCORSPreflightAllowsListedOrigin(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping end-to-end server test")
	}
	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, err := http.NewRequest(http.MethodOptions, srv.URL+"/api/projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://allowed.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://allowed.example" {
		t.Errorf("Access-Control-Allow-Origin = %q, want http://allowed.example", got)
	}
}

func TestCORSRejectsUnlistedOrigin(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping end-to-end server test")
	}
	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, err := http.NewRequest(http.MethodOptions, srv.URL+"/api/projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty for an unlisted origin", got)
	}
}
