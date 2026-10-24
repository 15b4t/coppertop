package assistant

import (
	"context"
	"errors"
	"testing"
)

var _ Model = (*FakeModel)(nil)

func TestFakeModelReplaysAndExhausts(t *testing.T) {
	f := &FakeModel{Script: []Response{{Message: Message{Role: RoleAssistant, Content: "a"}, Usage: Usage{TokensIn: 3, TokensOut: 1}}}}
	r, err := f.Generate(context.Background(), Request{System: "s"})
	if err != nil || r.Message.Content != "a" || r.Usage.TokensIn != 3 {
		t.Fatalf("first call: %+v %v", r, err)
	}
	_, err = f.Generate(context.Background(), Request{})
	if err == nil || ClassOf(err) != ErrClassOther {
		t.Fatalf("exhausted script should fail with class other, got %v", err)
	}
	if len(f.Requests) != 2 {
		t.Fatalf("requests recorded = %d, want 2", len(f.Requests))
	}
}

func TestFakeModelHonorsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&FakeModel{}).Generate(ctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func TestErrorClassAndRetryable(t *testing.T) {
	e := &Error{Class: ErrClassRateLimited, Err: errors.New("429")}
	if !e.Retryable() || ClassOf(e) != ErrClassRateLimited {
		t.Fatal("rate_limited must be retryable and classified")
	}
	if (&Error{Class: ErrClassAuth, Err: errors.New("x")}).Retryable() {
		t.Fatal("auth must not be retryable")
	}
	if ClassOf(errors.New("plain")) != ErrClassOther {
		t.Fatal("non-Error must classify as other")
	}
}

func TestUsageAdd(t *testing.T) {
	if got := (Usage{1, 2, 3}).Add(Usage{10, 20, 30}); got != (Usage{11, 22, 33}) {
		t.Fatalf("got %+v", got)
	}
}
