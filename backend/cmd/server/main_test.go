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
// Uses the production-default ISS-03 retention policy -- tests that need to
// force promotion/thinning/pruning behavior without hundreds of real saves
// use newTestServerWithRetentionConfig instead, with a small
// CHECKPOINT_PROMOTION_BYTES override.
func newTestServerWithPool(t *testing.T) (*httptest.Server, *auth.Service, *pgxpool.Pool) {
	t.Helper()
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{
		PromotionBytes: defaultCheckpointPromotionBytes,
		RetentionDepth: defaultCheckpointRetentionDepth,
	})
	return srv, authSvc, pool
}

// newTestServerWithRetentionConfig is newTestServerWithPool but with an
// explicit, test-chosen ISS-03 RetentionConfig -- e.g. a tiny
// PromotionBytes so a checkpoint-retention test can force promotion after a
// handful of real commands instead of needing to cross the real 3 MiB
// production default -- plus the raw objStore, for tests that need to
// corrupt a stored blob directly (checkpoint_retention_test.go's
// verify-before-delete guardrail test).
func newTestServerWithRetentionConfig(t *testing.T, retentionCfg RetentionConfig) (*httptest.Server, *auth.Service, *pgxpool.Pool, store.ObjectStore) {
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
	mux := newMux(pool, objStore, []string{"http://allowed.example"}, authSvc, t.TempDir(), retentionCfg,
		EvictionConfig{IdleTimeout: defaultEvictionIdleTimeout, MaxResidentSessions: defaultEvictionMaxResident})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, authSvc, pool, objStore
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

// testBoard returns a syntactically-identical-but-content-unique
// .kicad_pcb string on every call (a random nonce in an unrecognized
// trailing node, harmless to the lossless parser -- "unrecognized nodes are
// preserved verbatim", see docs/architecture/kicad-format-and-parsing.md).
// This matters now that uploads
// are content-addressed (see docs/architecture/storage-and-revisions.md):
// two tests uploading byte-
// identical content would dedupe against each other's blob_refs rows in
// this package's shared, persistent dev Postgres even though each test's
// object storage is its own fresh t.TempDir() -- a real mismatch between a
// long-lived DB and short-lived per-test storage that only this test
// package's environment has, not a production concern (a real deployment
// has exactly one object store, always consistent with its one database).
func testBoard(t *testing.T) string {
	t.Helper()
	return `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(footprint "R1" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001")
		(at 10 20)
	)
	(test_nonce "` + randomSuffix(t) + `")
)`
}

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
	board := testBoard(t)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(board))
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
	if string(downloaded) != board {
		t.Errorf("downloaded revision does not match the original board:\n  want: %q\n  got:  %q", board, downloaded)
	}
}

func TestUploadRejectsUnauthenticated(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Post(srv.URL+"/api/projects", "application/octet-stream", strings.NewReader(testBoard(t))) //nolint:noctx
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
	board := testBoard(t)
	setAccountLimits(t, pool, accountID, int64(len(board))-1, 50)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(board))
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

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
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

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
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
		req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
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

	uploadReq := authedRequest(t, ownerToken, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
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

	// Drain BOARD_LOAD_META + binary buffers + BOARD_LOAD_END.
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

// dialAndDrainBoardLoad connects to projectID's WS endpoint, reads and
// discards LEASE and the whole BOARD_LOAD sequence, and returns the open
// connection ready for mutation frames.
func dialAndDrainBoardLoad(t *testing.T, srv *httptest.Server, token, projectID string) *websocket.Conn {
	t.Helper()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	headers.Set("Origin", "http://allowed.example")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/projects/" + projectID
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial: %v (resp %v)", err, wsResp)
	}
	t.Cleanup(func() { _ = conn.Close() })

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("ReadMessage (LEASE): %v", err)
	}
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
	return conn
}

// moveAndAwaitAck sends one MOVE_COMPONENT for testUploadUUID and waits for
// its ACK, mirroring the wire exchange TestUploadThenConnectAndMutateOverWS
// already exercises, factored out so tests needing several successive
// mutations (to produce several distinct doc_versions/revisions) don't each
// reimplement the envelope.
func moveAndAwaitAck(t *testing.T, conn *websocket.Conn, seq int, docVersion int, x, y float64) {
	t.Helper()
	env := map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "MOVE_COMPONENT",
		"target_uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
		"parameters":  map[string]float64{"x": x, "y": y},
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
}

// TestSecondSaveSupersedesCheckpointAndRemainsDownloadable is
// docs/architecture/storage-and-revisions.md's core mechanism end to end,
// updated for ISS-03's retained-checkpoint
// behavior (see "Retained checkpoints, promotion, thinning, pruning"): a project's very FIRST save
// always becomes a retained checkpoint (the bootstrap rule,
// store.ShouldPromote's !hasRetainedFloor case) -- so it is exempt from
// demotion and a second save no longer supersedes it the way the pre-ISS-03
// version of this test asserted. What DOES still supersede in the original
// sense is a later, non-promoting checkpoint: revision 2 (small, doesn't
// cross the byte threshold, so not itself retained) IS demoted by a third
// save, while revision 1 (retained) survives untouched throughout. This
// exercises both halves of ISS-03 in one real end-to-end flow: a retained
// checkpoint surviving supersession, and reconstructRevision's base-switch
// correctly replaying revision 2 forward from revision 1's blob (not the
// original source) once revision 2's own uri is gone.
func TestSecondSaveSupersedesCheckpointAndRemainsDownloadable(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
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
	moveAndAwaitAck(t, conn, 1, 0, 55, 66)

	doSave := func() {
		t.Helper()
		req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/save", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("save status = %d, body = %s", resp.StatusCode, body)
		}
	}

	doSave() // revision 1: bootstrap -- always becomes retained (ISS-03)
	download1 := downloadRevision(t, srv, token, upload.ID, 1)

	moveAndAwaitAck(t, conn, 2, 1, 77, 88)
	doSave() // revision 2: small, not retained
	download2 := downloadRevision(t, srv, token, upload.ID, 2)

	rs := store.NewRevisionStore(pool)
	rev1, found, err := rs.Get(context.Background(), upload.ID, 1)
	if err != nil || !found {
		t.Fatalf("Get revision 1: found=%v err=%v", found, err)
	}
	if rev1.URI == "" {
		t.Error("revision 1's URI is empty, want non-empty -- ISS-03's bootstrap checkpoint must stay retained (never demoted by a later save)")
	}
	if !rev1.Retained {
		t.Error("revision 1's Retained = false, want true -- the very first checkpoint of a project's life always becomes retained")
	}

	moveAndAwaitAck(t, conn, 3, 2, 99, 11)
	doSave() // revision 3: small, not retained -- this is what actually supersedes revision 2

	rev1After, found, err := rs.Get(context.Background(), upload.ID, 1)
	if err != nil || !found {
		t.Fatalf("Get revision 1 (after save 3): found=%v err=%v", found, err)
	}
	if rev1After.URI == "" {
		t.Error("revision 1's URI is empty after a third save -- a retained checkpoint must never be demoted by ANY later save")
	}

	rev2, found, err := rs.Get(context.Background(), upload.ID, 2)
	if err != nil || !found {
		t.Fatalf("Get revision 2: found=%v err=%v", found, err)
	}
	if rev2.URI != "" {
		t.Errorf("revision 2's URI = %q, want empty -- it should be superseded by revision 3 (revision 2 was never retained)", rev2.URI)
	}

	checkpoint, found, err := rs.CurrentCheckpoint(context.Background(), upload.ID)
	if err != nil || !found || checkpoint.N != 3 {
		t.Fatalf("CurrentCheckpoint = %+v,%v, want revision 3", checkpoint, found)
	}

	// Revision 1 (still a live, retained checkpoint) downloads unchanged.
	download1Again := downloadRevision(t, srv, token, upload.ID, 1)
	if download1Again != download1 {
		t.Errorf("revision 1 download after later saves:\n  want: %q\n  got:  %q", download1, download1Again)
	}

	// Revision 2 must still download correctly even though its own
	// checkpoint blob is gone -- this is reconstructRevision's ISS-03
	// base-switch: replay forward from revision 1's still-live blob (the
	// nearest retained checkpoint at or before revision 2's doc_version),
	// not from the original source.
	download2Again := downloadRevision(t, srv, token, upload.ID, 2)
	if download2Again != download2 {
		t.Errorf("revision 2 download after supersession:\n  want: %q\n  got:  %q", download2, download2Again)
	}
	if download2Again == download1Again {
		t.Error("revision 2's content is identical to revision 1's, want the moved position reflected")
	}
}

func downloadRevision(t *testing.T, srv *httptest.Server, token, projectID string, n int) string {
	t.Helper()
	req := authedRequest(t, token, http.MethodGet,
		srv.URL+"/api/projects/"+projectID+"/revisions/"+strconv.Itoa(n)+"/download", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("download revision %d status = %d, body = %s", n, resp.StatusCode, body)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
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
	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc, t.TempDir(),
		RetentionConfig{PromotionBytes: defaultCheckpointPromotionBytes, RetentionDepth: defaultCheckpointRetentionDepth},
		EvictionConfig{IdleTimeout: defaultEvictionIdleTimeout, MaxResidentSessions: defaultEvictionMaxResident})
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
	mux := newMux(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc, t.TempDir(),
		RetentionConfig{PromotionBytes: defaultCheckpointPromotionBytes, RetentionDepth: defaultCheckpointRetentionDepth},
		EvictionConfig{IdleTimeout: defaultEvictionIdleTimeout, MaxResidentSessions: defaultEvictionMaxResident})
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
