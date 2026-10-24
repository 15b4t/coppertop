// Package gemini is the first assistant.Model adapter, over Google's generateContent REST API with plain
// net/http (no vendor SDK dependency). It is the only place that knows Gemini's wire format.
//
// STATUS: written against the documented generateContent shapes (ai.google.dev/api/generate-content,
// checked 2026-10-24) and tested against a local fake server. It has NOT been exercised against the live
// API, because no API key was available when it was written; TestLive runs when GEMINI_API_KEY is set.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
)

// DefaultBaseURL is the public API root.
const DefaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// Client implements assistant.Model. APIKey is server-side only and never appears in errors or logs.
type Client struct {
	APIKey    string
	ModelName string
	BaseURL   string
	HTTP      *http.Client
}

var _ assistant.Model = (*Client)(nil)

// ID implements assistant.Model.
func (c *Client) ID() string { return "gemini/" + c.ModelName }

type part struct {
	Text             string        `json:"text,omitempty"`
	Thought          bool          `json:"thought,omitempty"`
	ThoughtSignature string        `json:"thoughtSignature,omitempty"`
	FunctionCall     *functionCall `json:"functionCall,omitempty"`
	FunctionResponse *funcResponse `json:"functionResponse,omitempty"`
}

type functionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type funcResponse struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type funcDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type request struct {
	SystemInstruction *content  `json:"systemInstruction,omitempty"`
	Contents          []content `json:"contents"`
	Tools             []struct {
		FunctionDeclarations []funcDecl `json:"functionDeclarations"`
	} `json:"tools,omitempty"`
	GenerationConfig *struct {
		MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	} `json:"generationConfig,omitempty"`
}

type response struct {
	Candidates []struct {
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount        int `json:"promptTokenCount"`
		CachedContentTokenCount int `json:"cachedContentTokenCount"`
		CandidatesTokenCount    int `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
		ToolUsePromptTokenCount int `json:"toolUsePromptTokenCount"`
	} `json:"usageMetadata"`
}

// geminiSchema converts provider-neutral JSON Schema into Gemini's Schema subset: upper-case types, and the
// keywords it does not define (additionalProperties) dropped. Our own server-side validation stays strict.
func geminiSchema(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		switch k {
		case "additionalProperties":
			continue
		case "type":
			if s, ok := v.(string); ok {
				out[k] = strings.ToUpper(s)
				continue
			}
		case "properties":
			if m, ok := v.(map[string]any); ok {
				ps := map[string]any{}
				for name, sub := range m {
					if sm, ok := sub.(map[string]any); ok {
						ps[name] = geminiSchema(sm)
					}
				}
				out[k] = ps
				continue
			}
		case "items":
			if m, ok := v.(map[string]any); ok {
				out[k] = geminiSchema(m)
				continue
			}
		case "minItems", "maxItems":
			// Gemini's Schema carries these as int64-as-string.
			out[k] = fmt.Sprint(v)
			continue
		}
		out[k] = v
	}
	return out
}

func buildRequest(req assistant.Request) (request, error) {
	var r request
	if req.System != "" {
		r.SystemInstruction = &content{Parts: []part{{Text: req.System}}}
	}
	for _, m := range req.Messages {
		switch m.Role {
		case assistant.RoleUser:
			r.Contents = append(r.Contents, content{Role: "user", Parts: []part{{Text: m.Content}}})
		case assistant.RoleAssistant:
			if len(m.ProviderData) > 0 {
				var parts []part
				if err := json.Unmarshal(m.ProviderData, &parts); err != nil {
					return r, fmt.Errorf("gemini: bad provider data: %w", err)
				}
				r.Contents = append(r.Contents, content{Role: "model", Parts: parts})
				continue
			}
			var parts []part
			if m.Content != "" {
				parts = append(parts, part{Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				parts = append(parts, part{FunctionCall: &functionCall{ID: tc.ID, Name: tc.Name, Args: tc.Args}})
			}
			r.Contents = append(r.Contents, content{Role: "model", Parts: parts})
		case assistant.RoleTool:
			var result any = m.Content
			if json.Valid([]byte(m.Content)) {
				result = json.RawMessage(m.Content)
			}
			fr := part{FunctionResponse: &funcResponse{ID: m.ToolCallID, Name: m.ToolName, Response: map[string]any{"result": result}}}
			// Gemini wants all results for one model turn in a single user content.
			if n := len(r.Contents); n > 0 && r.Contents[n-1].Role == "user" && len(r.Contents[n-1].Parts) > 0 && r.Contents[n-1].Parts[0].FunctionResponse != nil {
				r.Contents[n-1].Parts = append(r.Contents[n-1].Parts, fr)
			} else {
				r.Contents = append(r.Contents, content{Role: "user", Parts: []part{fr}})
			}
		default:
			return r, fmt.Errorf("gemini: unknown role %q", m.Role)
		}
	}
	if len(req.Tools) > 0 {
		var decls []funcDecl
		for _, t := range req.Tools {
			decls = append(decls, funcDecl{Name: t.Name, Description: t.Description, Parameters: geminiSchema(t.Schema)})
		}
		r.Tools = append(r.Tools, struct {
			FunctionDeclarations []funcDecl `json:"functionDeclarations"`
		}{decls})
	}
	if req.MaxTokens > 0 {
		r.GenerationConfig = &struct {
			MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
		}{req.MaxTokens}
	}
	return r, nil
}

// Generate implements assistant.Model.
func (c *Client) Generate(ctx context.Context, req assistant.Request) (assistant.Response, error) {
	body, err := buildRequest(req)
	if err != nil {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassBadRequest, Err: err}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassBadRequest, Err: err}
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/models/"+c.ModelName+":generateContent", bytes.NewReader(payload))
	if err != nil {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOther, Err: err}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", c.APIKey)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 2 * time.Minute}
	}
	resp, err := hc.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return assistant.Response{}, ctx.Err()
		}
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOverloaded, Err: errors.New(redact(err.Error(), c.APIKey))}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOverloaded, Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		return assistant.Response{}, httpError(resp.StatusCode, raw, c.APIKey)
	}
	return parseResponse(raw)
}

func redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[redacted]")
}

func httpError(status int, raw []byte, key string) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	msg := redact(e.Error.Message, key)
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	class := assistant.ErrClassOther
	switch {
	case status == http.StatusTooManyRequests:
		class = assistant.ErrClassRateLimited
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		class = assistant.ErrClassAuth
	case status >= 500:
		class = assistant.ErrClassOverloaded
	case status == http.StatusBadRequest:
		class = assistant.ErrClassBadRequest
		if strings.Contains(strings.ToLower(msg), "token") && strings.Contains(strings.ToLower(msg), "exceed") {
			class = assistant.ErrClassContentLen
		}
	}
	return &assistant.Error{Class: class, Err: errors.New(msg)}
}

func parseResponse(raw []byte) (assistant.Response, error) {
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOther, Err: fmt.Errorf("gemini: undecodable response: %w", err)}
	}
	if r.PromptFeedback.BlockReason != "" {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassSafety, Err: fmt.Errorf("prompt blocked: %s", r.PromptFeedback.BlockReason)}
	}
	if len(r.Candidates) == 0 {
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOther, Err: errors.New("gemini: no candidates")}
	}
	cand := r.Candidates[0]
	switch cand.FinishReason {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "RECITATION":
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassSafety, Err: fmt.Errorf("finish reason %s", cand.FinishReason)}
	case "MALFORMED_FUNCTION_CALL", "MISSING_THOUGHT_SIGNATURE", "UNEXPECTED_TOOL_CALL", "MALFORMED_RESPONSE":
		return assistant.Response{}, &assistant.Error{Class: assistant.ErrClassOther, Err: fmt.Errorf("finish reason %s", cand.FinishReason)}
	}
	msg := assistant.Message{Role: assistant.RoleAssistant}
	var text strings.Builder
	for i, p := range cand.Content.Parts {
		if p.FunctionCall != nil {
			id := p.FunctionCall.ID
			if id == "" {
				id = fmt.Sprintf("call-%d", i)
			}
			msg.ToolCalls = append(msg.ToolCalls, assistant.ToolCall{ID: id, Name: p.FunctionCall.Name, Args: p.FunctionCall.Args})
		} else if p.Text != "" && !p.Thought {
			text.WriteString(p.Text)
		}
	}
	msg.Content = text.String()
	// Echo the model's parts back verbatim next turn (keeps thought signatures intact).
	if pd, err := json.Marshal(cand.Content.Parts); err == nil {
		msg.ProviderData = pd
	}
	u := r.UsageMetadata
	return assistant.Response{Message: msg, Usage: assistant.Usage{
		TokensIn:  u.PromptTokenCount + u.ToolUsePromptTokenCount,
		TokensOut: u.CandidatesTokenCount + u.ThoughtsTokenCount,
		CachedIn:  u.CachedContentTokenCount,
	}}, nil
}
