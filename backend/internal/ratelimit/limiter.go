// Package ratelimit implements the per-account tier of Phase 2's two-tier
// rate limiting (see docs/architecture/storage-and-revisions.md's
// "Per-account storage accounting is a deliberate over-count, not a bug",
// docs/history/plan/phase_02.md's R-ACC-8). The per-connection WS mutation limit
// from Phase 1
// (internal/ws's own rateLimiter, unchanged) is the other tier; this package
// is the new one, keyed by account ID rather than by connection, so it can
// gate stateless HTTP requests (upload, save, and eventually batch-tooling)
// where there is no long-lived connection object to hold the counter.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter is a fixed-window limiter per key, the same shape as
// internal/ws's per-connection rateLimiter generalized to an arbitrary
// string key. One bucket is kept per key for the process lifetime -- for
// account-ID keys this is bounded by the number of distinct accounts that
// have made a request, which is small enough (a few dozen bytes each) not
// to need eviction in this phase.
type Limiter struct {
	limit  int
	window time.Duration

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	windowStart time.Time
	count       int
}

// New returns a Limiter allowing up to limit calls per window, per key.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, buckets: make(map[string]*bucket)}
}

// Allow reports whether key may proceed now, consuming one unit of its
// budget if so.
func (l *Limiter) Allow(key string) bool {
	return l.allowAt(key, time.Now())
}

func (l *Limiter) allowAt(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{}
		l.buckets[key] = b
	}
	if now.Sub(b.windowStart) >= l.window {
		b.windowStart = now
		b.count = 0
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}
