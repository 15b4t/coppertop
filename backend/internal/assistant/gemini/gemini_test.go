package gemini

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
)

func serve(t *testing.T, status int, body string, capture *[]byte, hdr *http.Header) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if capture != nil {
			*capture, _ = io.ReadAll(r.Body)
		}
		if hdr != nil {
			*hdr = r.Header.Clone()
		}
		if !strings.HasSuffix(r.URL.Path, "/models/m1:generateContent") {
			t.Errorf("path %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Client{APIKey: "SECRETKEY", ModelName: "m1", BaseURL: srv.URL}
}

const toolResp = `{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[
 {"thought":true,"text":"thinking"},
 {"text":"hello "},
 {"functionCall":{"name":"list_nets","args":{"limit":3}},"thoughtSignature":"c2ln"}]}}],
 "usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":4,"candidatesTokenCount":5,"thoughtsTokenCount":2}}`

func TestGenerateParsesTextToolCallUsageAndKeepsSignature(t *testing.T) {
	var body []byte
	var hdr http.Header
	c := serve(t, 200, toolResp, &body, &hdr)
	r, err := c.Generate(context.Background(), assistant.Request{System: "sys", MaxTokens: 100,
		Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "hi"}},
		Tools: []assistant.ToolSpec{{Name: "list_nets", Description: "d", Schema: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{"limit": map[string]any{"type": "integer"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Message.Content != "hello " || len(r.Message.ToolCalls) != 1 || r.Message.ToolCalls[0].Name != "list_nets" {
		t.Fatalf("message: %+v", r.Message)
	}
	if r.Usage.TokensIn != 10 || r.Usage.TokensOut != 7 || r.Usage.CachedIn != 4 {
		t.Fatalf("usage %+v", r.Usage)
	}
	if !strings.Contains(string(r.Message.ProviderData), "c2ln") {
		t.Fatal("thought signature must survive in ProviderData")
	}
	if hdr.Get("x-goog-api-key") != "SECRETKEY" {
		t.Fatal("api key must travel in the header")
	}
	if strings.Contains(string(body), "SECRETKEY") || strings.Contains(string(body), "additionalProperties") {
		t.Fatalf("key must not be in the body and additionalProperties must be stripped: %s", body)
	}
	if !strings.Contains(string(body), `"INTEGER"`) || !strings.Contains(string(body), `"maxOutputTokens":100`) || !strings.Contains(string(body), `"systemInstruction"`) {
		t.Fatalf("request shape: %s", body)
	}
}

func TestRequestEchoesModelPartsAndMergesToolResults(t *testing.T) {
	var body []byte
	c := serve(t, 200, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"done"}]}}]}`, &body, nil)
	_, err := c.Generate(context.Background(), assistant.Request{Messages: []assistant.Message{
		{Role: assistant.RoleUser, Content: "q"},
		{Role: assistant.RoleAssistant, ProviderData: json.RawMessage(`[{"functionCall":{"id":"a","name":"x","args":{}},"thoughtSignature":"c2ln"},{"functionCall":{"id":"b","name":"y","args":{}}}]`)},
		{Role: assistant.RoleTool, ToolCallID: "a", ToolName: "x", Content: `{"ok":1}`},
		{Role: assistant.RoleTool, ToolCallID: "b", ToolName: "y", Content: `{"ok":2}`},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Contents []struct {
			Role  string
			Parts []map[string]any
		}
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Contents) != 3 {
		t.Fatalf("want user, model, one merged user content; got %d: %s", len(got.Contents), body)
	}
	if got.Contents[1].Role != "model" || got.Contents[1].Parts[0]["thoughtSignature"] != "c2ln" {
		t.Fatalf("model turn not echoed verbatim: %s", body)
	}
	if got.Contents[2].Role != "user" || len(got.Contents[2].Parts) != 2 {
		t.Fatalf("tool results not merged: %s", body)
	}
}

func TestErrorClassesAndKeyRedaction(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   assistant.ErrorClass
	}{
		{429, `{"error":{"message":"quota"}}`, assistant.ErrClassRateLimited},
		{503, `{"error":{"message":"busy"}}`, assistant.ErrClassOverloaded},
		{401, `{"error":{"message":"bad key SECRETKEY"}}`, assistant.ErrClassAuth},
		{400, `{"error":{"message":"input token count exceeds the maximum"}}`, assistant.ErrClassContentLen},
		{400, `{"error":{"message":"bad"}}`, assistant.ErrClassBadRequest},
	}
	for _, c := range cases {
		_, err := serve(t, c.status, c.body, nil, nil).Generate(context.Background(), assistant.Request{Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "x"}}})
		if assistant.ClassOf(err) != c.want {
			t.Errorf("status %d: class %s, want %s (%v)", c.status, assistant.ClassOf(err), c.want, err)
		}
		if err != nil && strings.Contains(err.Error(), "SECRETKEY") {
			t.Errorf("api key leaked into error: %v", err)
		}
	}
}

func TestSafetyAndBlocked(t *testing.T) {
	for _, body := range []string{
		`{"candidates":[{"finishReason":"SAFETY","content":{"parts":[]}}]}`,
		`{"promptFeedback":{"blockReason":"SAFETY"}}`,
	} {
		_, err := serve(t, 200, body, nil, nil).Generate(context.Background(), assistant.Request{Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "x"}}})
		if assistant.ClassOf(err) != assistant.ErrClassSafety {
			t.Errorf("want safety, got %v", err)
		}
	}
	_, err := serve(t, 200, `{"candidates":[{"finishReason":"MISSING_THOUGHT_SIGNATURE","content":{"parts":[]}}]}`, nil, nil).Generate(context.Background(), assistant.Request{Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "x"}}})
	if assistant.ClassOf(err) != assistant.ErrClassOther {
		t.Errorf("missing thought signature: %v", err)
	}
}

func TestContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := serve(t, 200, toolResp, nil, nil).Generate(ctx, assistant.Request{Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "x"}}})
	if err == nil {
		t.Fatal("cancelled context must fail")
	}
}

// TestLive talks to the real API. It only runs when GEMINI_API_KEY (and optionally GEMINI_MODEL) are set.
func TestLive(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Skip("GEMINI_API_KEY not set: adapter is untested against the live API")
	}
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = os.Getenv("ASSISTANT_MODEL")
	}
	if model == "" {
		t.Skip("set GEMINI_MODEL to a current model id")
	}
	c := &Client{APIKey: key, ModelName: model}
	r, err := c.Generate(context.Background(), assistant.Request{
		Messages: []assistant.Message{{Role: assistant.RoleUser, Content: "Call the tool ping with no arguments."}},
		Tools:    []assistant.ToolSpec{{Name: "ping", Description: "ping", Schema: map[string]any{"type": "object", "properties": map[string]any{}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Message.ToolCalls) == 0 || r.Usage.TokensIn == 0 {
		t.Fatalf("expected a tool call and usage: %+v", r)
	}
}
