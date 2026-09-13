package main

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/ratelimit"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// Placeholder per-account rate-limit budgets (see
// docs/architecture/manufacturing-and-batch-tooling.md's "Rate limiting",
// R-ACC-8): batch-tooling deliberately tightest of the three since a
// kicad-cli invocation is orders of magnitude more expensive than an upload
// or save. These numbers are not a product decision, the same way
// migrations/0002_accounts.sql's default storage_quota_bytes isn't --
// they're a real, enforced starting point pending real usage data, not a
// guessed-final value presented as settled.
const (
	uploadLimitPerMinute = 10
	saveLimitPerMinute   = 30
	batchLimitPerMinute  = 6 // tightest of the three: a kicad-cli invocation costs far more than a save
)

// Limits bundles the per-account storage/project-count quota store with the
// per-account tier of Phase 2's two-tier rate limiting. The other tier --
// Phase 1's existing per-connection WS mutation limit -- is unchanged and
// lives in internal/ws.
type Limits struct {
	Quota *store.QuotaStore

	uploadLimiter *ratelimit.Limiter
	saveLimiter   *ratelimit.Limiter
	batchLimiter  *ratelimit.Limiter
}

func newLimits(pool *pgxpool.Pool) *Limits {
	return &Limits{
		Quota:         store.NewQuotaStore(pool),
		uploadLimiter: ratelimit.New(uploadLimitPerMinute, time.Minute),
		saveLimiter:   ratelimit.New(saveLimitPerMinute, time.Minute),
		batchLimiter:  ratelimit.New(batchLimitPerMinute, time.Minute),
	}
}

func (l *Limits) allowUpload(accountID string) bool { return l.uploadLimiter.Allow(accountID) }
func (l *Limits) allowSave(accountID string) bool   { return l.saveLimiter.Allow(accountID) }
func (l *Limits) allowBatch(accountID string) bool  { return l.batchLimiter.Allow(accountID) }

// writeError writes the same {type, code, fatal} shape handleSave's
// SAVE_VERIFY_FAILED response already established, so every REST error this
// package returns beyond a bare status code is one consistent, machine-
// distinguishable shape.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"type": "ERROR", "code": code, "fatal": false})
}
