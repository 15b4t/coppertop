package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

func assistantServer(t *testing.T, ad *assistantDeps) (*httptest.Server, *auth.Service, string) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	if ad != nil {
		ad.runs = store.NewAssistantRunStore(pool)
	}
	authSvc := auth.New(pool, mail.NewDevSender())
	mux := newMuxWithAssistant(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc, t.TempDir(),
		RetentionConfig{PromotionBytes: defaultCheckpointPromotionBytes, RetentionDepth: defaultCheckpointRetentionDepth},
		EvictionConfig{IdleTimeout: defaultEvictionIdleTimeout, MaxResidentSessions: defaultEvictionMaxResident}, ad)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	token := signupAndLogin(t, authSvc)
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var up uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil || up.ID == "" {
		t.Fatalf("upload: %v %+v", err, up)
	}
	return srv, authSvc, token + "|" + up.ID
}

func fakeDeps(m assistant.Model) *assistantDeps {
	return &assistantDeps{model: m, ceilings: budget.DefaultCeilings(), gate: budget.NewGate(budget.Limits{}, nil, false), estTokens: 100}
}

func ask(t *testing.T, srv *httptest.Server, token, id, body string) (*http.Response, string) {
	t.Helper()
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+id+"/assistant/ask", strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAssistantRouteAbsentWhenOff(t *testing.T) {
	srv, _, tp := assistantServer(t, nil)
	parts := strings.SplitN(tp, "|", 2)
	resp, _ := ask(t, srv, parts[0], parts[1], `{"question":"hi"}`)
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("assistant route must not exist when off, got %d", resp.StatusCode)
	}
}

func TestAssistantAskEndToEnd(t *testing.T) {
	m := &assistant.FakeModel{Script: []assistant.Response{
		{Message: assistant.Message{Role: assistant.RoleAssistant, ToolCalls: []assistant.ToolCall{{ID: "1", Name: "board_summary", Args: json.RawMessage(`{}`)}}}, Usage: assistant.Usage{TokensIn: 50, TokensOut: 2}},
		{Message: assistant.Message{Role: assistant.RoleAssistant, Content: "One component."}, Usage: assistant.Usage{TokensIn: 60, TokensOut: 4}},
	}}
	ad := fakeDeps(m)
	srv, _, tp := assistantServer(t, ad)
	token, id, _ := strings.Cut(tp, "|")

	if resp, _ := ask(t, srv, "", id, `{"question":"hi"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", resp.StatusCode)
	}
	if resp, _ := ask(t, srv, token, id, `{"question":"  "}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty question: %d", resp.StatusCode)
	}
	other := signupAndLogin(t, ad.authSvc)
	if resp, _ := ask(t, srv, other, id, `{"question":"hi","skip_drc":true}`); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a non-owner must not reach the assistant: %d", resp.StatusCode)
	}

	resp, body := ask(t, srv, token, id, `{"question":"what is on the board?","skip_drc":true}`)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d type %s: %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if !strings.Contains(body, "event: tool") || !strings.Contains(body, "event: answer") || !strings.Contains(body, "One component.") {
		t.Fatalf("stream missing events: %s", body)
	}
	if !strings.Contains(body, `"unsourced":true`) {
		t.Fatalf("an answer with no citation must be flagged unsourced: %s", body)
	}

	// The run was recorded, with usage but no prompt/answer text.
	var n, in int
	if err := ad.pool.QueryRow(context.Background(), `SELECT COUNT(*), COALESCE(SUM(tokens_in),0) FROM assistant_runs WHERE project_id = $1`, id).Scan(&n, &in); err != nil {
		t.Fatal(err)
	}
	if n != 1 || in != 110 {
		t.Fatalf("assistant_runs rows=%d tokens_in=%d", n, in)
	}
	// ...and nothing in the board changed: doc_version still 0 (no command rows).
	var cmds int
	if err := ad.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM session_commands WHERE project_id = $1`, id).Scan(&cmds); err != nil {
		t.Fatal(err)
	}
	if cmds != 0 {
		t.Fatalf("the analysis assistant wrote %d commands", cmds)
	}
}

func TestAssistantKillSwitchAndRate(t *testing.T) {
	ad := fakeDeps(&assistant.FakeModel{Script: []assistant.Response{
		{Message: assistant.Message{Role: assistant.RoleAssistant, Content: "ok"}, Usage: assistant.Usage{TokensIn: 140, TokensOut: 10}},
	}})
	ad.gate = budget.NewGate(budget.Limits{AccountTokensPerMinute: 150}, nil, false)
	srv, _, tp := assistantServer(t, ad)
	token, id, _ := strings.Cut(tp, "|")

	ad.gate.SetKilled(true)
	if resp, body := ask(t, srv, token, id, `{"question":"hi","skip_drc":true}`); resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, "ASSISTANT_DISABLED") {
		t.Fatalf("kill switch: %d %s", resp.StatusCode, body)
	}
	ad.gate.SetKilled(false)
	if resp, _ := ask(t, srv, token, id, `{"question":"hi","skip_drc":true}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("first run should pass: %d", resp.StatusCode)
	}
	if resp, body := ask(t, srv, token, id, `{"question":"hi again","skip_drc":true}`); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second run within the minute should hit the rate limit: %d %s", resp.StatusCode, body)
	}
}

func TestAssistantFromEnvFailsClosed(t *testing.T) {
	t.Setenv("ASSISTANT_ENABLED", "")
	if assistantFromEnv(nil) != nil {
		t.Fatal("off by default")
	}
	t.Setenv("ASSISTANT_ENABLED", "true")
	t.Setenv("GEMINI_API_KEY", "")
	if assistantFromEnv(nil) != nil {
		t.Fatal("enabled without a key must stay off")
	}
	t.Setenv("GEMINI_API_KEY", "k")
	t.Setenv("ASSISTANT_MODEL", "")
	if assistantFromEnv(nil) != nil {
		t.Fatal("enabled without a model id must stay off (no default model is guessed)")
	}
	t.Setenv("ASSISTANT_MODEL", "m")
	t.Setenv("ASSISTANT_PRICES", "not json")
	if assistantFromEnv(nil) != nil {
		t.Fatal("bad prices must keep it off")
	}
}
