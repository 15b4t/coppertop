package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	"github.com/jackc/pgx/v5/pgxpool"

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
	srv, authSvc, _ := newTestServerWithPool(t)
	return srv, authSvc
}

// newTestServerWithPool is newTestServerWithAuth plus the raw pool, for
// tests that need to directly manipulate an account's quota/rate-limit
// columns (there is no HTTP endpoint for that yet -- account self-service
// quota changes aren't in this phase's scope) to exercise S2-7 against a
// real over-quota attempt rather than just reading the enforcement code.
func newTestServerWithPool(t *testing.T) (*httptest.Server, *auth.Service, *pgxpool.Pool) {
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
	return srv, authSvc, pool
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

func accountIDForToken(t *testing.T, pool *pgxpool.Pool, token string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	var id string
	err := pool.QueryRow(context.Background(),
		`SELECT account_id FROM sessions WHERE token_hash = $1`, hex.EncodeToString(sum[:]),
	).Scan(&id)
	if err != nil {
		t.Fatalf("looking up account for token: %v", err)
	}
	return id
}

func setAccountLimits(t *testing.T, pool *pgxpool.Pool, accountID string, storageQuotaBytes int64, projectCountLimit int) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
		UPDATE accounts SET storage_quota_bytes = $2, project_count_limit = $3 WHERE id = $1
	`, accountID, storageQuotaBytes, projectCountLimit)
	if err != nil {
		t.Fatalf("setAccountLimits: %v", err)
	}
}

// TestUploadStorageQuotaExceeded is S2-7: an upload that would exceed an
// account's storage quota is rejected before any bytes are written and
// before any project row is created -- verified against a real over-quota
// attempt, not just by reading ReserveStorage's implementation.
func TestUploadStorageQuotaExceeded(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	setAccountLimits(t, pool, accountID, int64(len(testBoard))-1, 50)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 413; body = %s", resp.StatusCode, body)
	}

	usage, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.StorageBytesUsed != 0 {
		t.Errorf("StorageBytesUsed = %d, want 0 (rejected upload must not increment)", usage.StorageBytesUsed)
	}
	if usage.ProjectCount != 0 {
		t.Errorf("ProjectCount = %d, want 0 (rejected upload must not create a project)", usage.ProjectCount)
	}

	var projectRows int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM projects WHERE account_id = $1`, accountID,
	).Scan(&projectRows); err != nil {
		t.Fatal(err)
	}
	if projectRows != 0 {
		t.Errorf("projects rows for account = %d, want 0", projectRows)
	}
}

// TestUploadProjectCountLimitExceeded is S2-7's project-count counterpart.
func TestUploadProjectCountLimitExceeded(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	setAccountLimits(t, pool, accountID, 1_000_000, 0)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 403; body = %s", resp.StatusCode, body)
	}
}

// TestSaveStorageQuotaExceeded confirms S2-7 also holds on the save path,
// not just upload: a save that would push an account over quota is
// rejected before the revision is written, and the quota reservation from
// the earlier successful upload is left exactly as it was.
func TestSaveStorageQuotaExceeded(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	accountID := accountIDForToken(t, pool, token)
	usageBefore, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	// Leave no headroom for the save's own (re-serialized, similarly sized) write.
	setAccountLimits(t, pool, accountID, usageBefore.StorageBytesUsed, 50)

	saveReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
	saveResp, err := http.DefaultClient.Do(saveReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusRequestEntityTooLarge {
		body, _ := io.ReadAll(saveResp.Body)
		t.Fatalf("save status = %d, want 413; body = %s", saveResp.StatusCode, body)
	}

	usageAfter, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usageAfter.StorageBytesUsed != usageBefore.StorageBytesUsed {
		t.Errorf("StorageBytesUsed changed from %d to %d after a rejected save",
			usageBefore.StorageBytesUsed, usageAfter.StorageBytesUsed)
	}
}

// TestUploadRateLimited is R-ACC-8's per-account tier: exceeding
// uploadLimitPerMinute in a minute gets a distinguishable 429, not a
// generic failure or a silent queue.
func TestUploadRateLimited(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	var lastStatus int
	for i := 0; i < uploadLimitPerMinute+1; i++ {
		req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		lastStatus = resp.StatusCode
		_ = resp.Body.Close()
		if i < uploadLimitPerMinute && lastStatus != http.StatusCreated {
			t.Fatalf("upload %d status = %d, want 201 (within limit)", i, lastStatus)
		}
	}
	if lastStatus != http.StatusTooManyRequests {
		t.Errorf("final upload status = %d, want 429", lastStatus)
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
