package assistant

import (
	"context"
	"errors"
	"testing"
	"time"
)

type flakyModel struct {
	errs  []error // returned in order, then success
	calls int
}

func (f *flakyModel) ID() string { return "fake/flaky" }
func (f *flakyModel) Generate(context.Context, Request) (Response, error) {
	f.calls++
	if f.calls <= len(f.errs) {
		return Response{}, f.errs[f.calls-1]
	}
	return Response{Message: Message{Content: "ok"}}, nil
}

func rateLimited() error { return &Error{Class: ErrClassRateLimited, Err: errors.New("429")} }

func newTestRetry(m Model, p RetryPolicy, slept *[]time.Duration) Model {
	r := WithRetry(m, p).(*retryModel)
	r.sleep = func(ctx context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return ctx.Err()
	}
	return r
}

func TestRetryRecoversFromTransientErrors(t *testing.T) {
	f := &flakyModel{errs: []error{rateLimited(), &Error{Class: ErrClassOverloaded, Err: errors.New("503")}}}
	var slept []time.Duration
	m := newTestRetry(f, RetryPolicy{MaxRetries: 4, Base: 4 * time.Second, Max: 32 * time.Second}, &slept)
	resp, err := m.Generate(context.Background(), Request{})
	if err != nil || resp.Message.Content != "ok" {
		t.Fatalf("got %v, %v", resp, err)
	}
	if f.calls != 3 || len(slept) != 2 {
		t.Fatalf("calls=%d sleeps=%v", f.calls, slept)
	}
	// Delays double: attempt 1 waits in [2s,4s], attempt 2 in [4s,8s].
	if slept[0] < 2*time.Second || slept[0] > 4*time.Second || slept[1] < 4*time.Second || slept[1] > 8*time.Second {
		t.Fatalf("backoff out of range: %v", slept)
	}
}

func TestRetryGivesUpAfterMaxRetries(t *testing.T) {
	f := &flakyModel{errs: []error{rateLimited(), rateLimited(), rateLimited(), rateLimited()}}
	var slept []time.Duration
	m := newTestRetry(f, RetryPolicy{MaxRetries: 2, Base: time.Second, Max: time.Second}, &slept)
	_, err := m.Generate(context.Background(), Request{})
	if ClassOf(err) != ErrClassRateLimited {
		t.Fatalf("want rate_limited surfaced, got %v", err)
	}
	if f.calls != 3 {
		t.Fatalf("1 attempt + 2 retries expected, got %d calls", f.calls)
	}
}

func TestRetrySkipsNonRetryableErrors(t *testing.T) {
	for _, class := range []ErrorClass{ErrClassAuth, ErrClassBadRequest, ErrClassSafety, ErrClassContentLen, ErrClassOther} {
		f := &flakyModel{errs: []error{&Error{Class: class, Err: errors.New("x")}}}
		var slept []time.Duration
		m := newTestRetry(f, DefaultRetryPolicy, &slept)
		if _, err := m.Generate(context.Background(), Request{}); ClassOf(err) != class {
			t.Fatalf("%s: got %v", class, err)
		}
		if f.calls != 1 || len(slept) != 0 {
			t.Fatalf("%s retried: calls=%d", class, f.calls)
		}
	}
}

func TestRetryDelayIsCapped(t *testing.T) {
	f := &flakyModel{errs: []error{rateLimited(), rateLimited(), rateLimited(), rateLimited()}}
	var slept []time.Duration
	m := newTestRetry(f, RetryPolicy{MaxRetries: 4, Base: 4 * time.Second, Max: 5 * time.Second}, &slept)
	if _, err := m.Generate(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
	for _, d := range slept {
		if d > 5*time.Second {
			t.Fatalf("delay %v exceeds cap", d)
		}
	}
}

// The caller's context bounds the whole call: a deadline during backoff must end the retry loop promptly
// instead of letting retries outlive the run's wall-clock ceiling.
func TestRetrySleepHonorsContextDeadline(t *testing.T) {
	f := &flakyModel{errs: []error{rateLimited(), rateLimited(), rateLimited()}}
	m := WithRetry(f, RetryPolicy{MaxRetries: 4, Base: time.Minute, Max: time.Minute})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := m.Generate(ctx, Request{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	if time.Since(start) > 2*time.Second || f.calls != 1 {
		t.Fatalf("did not stop promptly: %v, calls=%d", time.Since(start), f.calls)
	}
}
