package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// newTestServer wires the real mux against a real Postgres (DATABASE_URL)
// and a temp-dir LocalDiskStore. Skipped unless DATABASE_URL is set.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv, _ := newTestServerWithAuth(t)
	return srv
}

// newTestServerWithAuth is newTestServer plus the auth.Service backing it,
// for tests that need to sign up more than one account (tenant-isolation
// tests) rather than just the one authedRequest already provisions.
func newTestServerWithAuth(t *testing.T) (*httptest.Server, *auth.Service) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping end-to-end server test")
	}

	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := store.ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}

	authSvc := auth.New(pool, mail.NewDevSender())
	objStore := &store.LocalDiskStore{Root: t.TempDir()}
	mux := newMux(pool, objStore, []string{"http://allowed.example"}, authSvc)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, authSvc
}

// signupAndLogin creates a fresh account against authSvc (bypassing HTTP,
// since these tests are about the upload/save/download/WS paths, not the
// signup flow itself -- that's internal/auth's own test suite) and returns a
// session token an authedRequest can use.
func signupAndLogin(t *testing.T, authSvc *auth.Service) string {
	t.Helper()
	ctx := context.Background()
	email := "test-" + randomSuffix(t) + "@example.com"
	const password = "correct-horse-battery-staple"
	if _, err := authSvc.Signup(ctx, email, password); err != nil {
		t.Fatalf("Signup: %v", err)
	}
	token, _, err := authSvc.Login(ctx, email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	return token
}

func randomSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

const testBoard = `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(footprint "R1" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001")
		(at 10 20)
	)
)`

func authedRequest(t *testing.T, token, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestUploadThenDownloadRoundTrip(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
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

	saveReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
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

	downloadReq := authedRequest(t, token, http.MethodGet,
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
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader("not a kicad file"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

// TestCrossAccountAccessDenied is S2-6/R-ACC-4: an account can only ever
// reach its own projects, verified against a real second account attempting
// save/download, not just by reading Owns's implementation.
func TestCrossAccountAccessDenied(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, ownerToken, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	resp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	saveReq := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
	saveResp, err := http.DefaultClient.Do(saveReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusForbidden {
		t.Errorf("save by non-owner status = %d, want 403", saveResp.StatusCode)
	}

	downloadReq := authedRequest(t, otherToken, http.MethodGet,
		srv.URL+"/api/projects/"+upload.ID+"/revisions/1/download", nil)
	downloadResp, err := http.DefaultClient.Do(downloadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = downloadResp.Body.Close() }()
	if downloadResp.StatusCode != http.StatusForbidden {
		t.Errorf("download by non-owner status = %d, want 403", downloadResp.StatusCode)
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+otherToken)
	headers.Set("Origin", "http://allowed.example")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/projects/" + upload.ID
	_, wsResp, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err == nil {
		t.Fatal("expected WS dial by non-owner to fail")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusForbidden {
		t.Errorf("WS dial by non-owner status = %v, want 403", wsResp)
	}
}

func TestUploadThenConnectAndMutateOverWS(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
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
	headers.Set("Authorization", "Bearer "+token)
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
	if err := store.ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	authSvc := auth.New(pool, mail.NewDevSender())
	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc)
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
	if err := store.ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	authSvc := auth.New(pool, mail.NewDevSender())
	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc)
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
