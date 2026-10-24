// Package assistant is Phase 6's AI layer. It is deliberately provider-agnostic: the rest of the package
// talks to a Model, never to a vendor SDK, so swapping Gemini for another provider is an adapter change.
// Nothing here may depend on one vendor's quirks (prompt caching, thinking modes, strict schemas); tool
// arguments are always re-validated server-side (see package ops).
//
// The assistant has no privileged write path: it only ever produces proposals made of ops.Op values, which
// replay as ordinary session commands (CLAUDE.md, AI non-negotiable 1).
package assistant

import (
	"context"
	"encoding/json"
	"errors"
)

// Role of a Message in a conversation.
type Role string

// Roles of conversation turns.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ToolSpec describes one callable tool in provider-neutral form. Schema is plain JSON Schema; each adapter
// translates it to its provider's function-calling format.
type ToolSpec struct {
	Name        string
	Description string
	Schema      map[string]any
}

// ToolCall is a model's request to call a tool. Args is untrusted model output and must be validated.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
}

// Message is one conversation turn. A tool result carries ToolCallID and Content.
type Message struct {
	Role       Role
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	// ToolName names the tool a RoleTool message answers (some providers key results by name).
	ToolName string
	// ProviderData is an opaque blob an adapter attached to a model turn that it needs echoed back verbatim on
	// the next request (e.g. a provider's reasoning signatures). Core code must carry it unchanged and never
	// read it.
	ProviderData json.RawMessage
}

// Usage is what one Generate call cost. CachedIn is zero for providers without caching.
type Usage struct {
	TokensIn  int `json:"tokens_in"`
	TokensOut int `json:"tokens_out"`
	CachedIn  int `json:"cached_in"`
}

// Add returns the sum of u and o.
func (u Usage) Add(o Usage) Usage {
	return Usage{u.TokensIn + o.TokensIn, u.TokensOut + o.TokensOut, u.CachedIn + o.CachedIn}
}

// Request is one model invocation. Providers must not retain state between calls; the caller owns history.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxTokens int
}

// Response is the model's next turn plus its cost.
type Response struct {
	Message Message
	Usage   Usage
}

// ErrorClass is the closed set of failure kinds a caller must be able to react to without knowing the
// provider. Adapters map their native errors onto it.
type ErrorClass string

// Provider-neutral failure classes.
const (
	ErrClassRateLimited ErrorClass = "rate_limited"
	ErrClassOverloaded  ErrorClass = "overloaded"
	ErrClassBadRequest  ErrorClass = "bad_request"
	ErrClassAuth        ErrorClass = "auth"
	ErrClassContentLen  ErrorClass = "context_length"
	ErrClassSafety      ErrorClass = "safety"
	ErrClassOther       ErrorClass = "other"
)

// Error is a provider failure with a provider-neutral class.
type Error struct {
	Class ErrorClass
	Err   error
}

func (e *Error) Error() string { return "assistant: " + string(e.Class) + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Retryable reports whether trying again later can succeed.
func (e *Error) Retryable() bool {
	return e.Class == ErrClassRateLimited || e.Class == ErrClassOverloaded
}

// ClassOf returns err's ErrorClass, or ErrClassOther if it is not an *Error.
func ClassOf(err error) ErrorClass {
	var ae *Error
	if errors.As(err, &ae) {
		return ae.Class
	}
	return ErrClassOther
}

// Model is the one seam to an LLM provider. Implementations must be safe for concurrent use, must honor ctx
// cancellation, and must never be called while holding a session lock (AI non-negotiable 6).
type Model interface {
	// ID is "<provider>/<model>" for run accounting and eval records.
	ID() string
	Generate(ctx context.Context, req Request) (Response, error)
}
