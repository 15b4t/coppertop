package assistant

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"
)

// RetryPolicy bounds how a transient provider failure (rate limit, overload) is retried. Retries live
// at the Model seam so every caller (analysis, proposer, eval) gets them, while the caller's context
// still owns the wall-clock ceiling: a retry sleep is cut short by ctx and never extends a run.
type RetryPolicy struct {
	MaxRetries int           // retries after the first attempt
	Base       time.Duration // delay before the first retry; doubles each retry
	Max        time.Duration // cap on a single delay
}

// DefaultRetryPolicy fits per-minute quota windows: the delays sum to about a minute, enough for one
// window to roll over without letting a single model call run unbounded.
var DefaultRetryPolicy = RetryPolicy{MaxRetries: 4, Base: 4 * time.Second, Max: 32 * time.Second}

type retryModel struct {
	Model
	policy RetryPolicy
	// sleep is a field so tests can run without real waiting; it must return early on ctx cancellation.
	sleep func(ctx context.Context, d time.Duration) error
}

// WithRetry wraps m so Retryable errors are retried with jittered exponential backoff. Non-retryable
// errors (auth, bad request, safety, context length) are returned immediately: retrying cannot fix them.
func WithRetry(m Model, p RetryPolicy) Model {
	return &retryModel{Model: m, policy: p, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Generate implements Model.
func (r *retryModel) Generate(ctx context.Context, req Request) (Response, error) {
	delay := r.policy.Base
	for attempt := 0; ; attempt++ {
		resp, err := r.Model.Generate(ctx, req)
		if err == nil {
			return resp, nil
		}
		var ae *Error
		if !errors.As(err, &ae) || !ae.Retryable() || attempt >= r.policy.MaxRetries {
			return resp, err
		}
		// Full jitter on the upper half keeps concurrent runs from retrying in lockstep.
		wait := delay/2 + rand.N(delay/2+1)
		if serr := r.sleep(ctx, wait); serr != nil {
			return Response{}, serr
		}
		if delay *= 2; delay > r.policy.Max {
			delay = r.policy.Max
		}
	}
}
