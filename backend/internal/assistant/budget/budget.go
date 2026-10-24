// Package budget is Phase 6 Track A4: hard limits on what an assistant run may cost. Ceilings are enforced,
// not merely monitored (agent contract 3.8): the run loop charges every model call, tool call, iteration and
// DRC run against a Meter, and the Meter refuses the charge that would cross a ceiling. A global kill switch,
// per-account and platform-wide token-rate backpressure, and per-account daily spend caps gate a run before
// it starts. Prices are configuration, never guessed: an unpriced model reports an unknown cost.
package budget

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
)

// Ceilings bound one run. Zero in any field means "use the default"; there is no unlimited setting.
type Ceilings struct {
	MaxTokens     int // input + output, summed over every model call in the run
	MaxToolCalls  int
	MaxIterations int // model round trips
	MaxDRCRuns    int
	WallClock     time.Duration
}

// DefaultCeilings are the v1 per-proposal limits (agent contract 3.8, iterations default 12).
func DefaultCeilings() Ceilings {
	return Ceilings{MaxTokens: 200_000, MaxToolCalls: 40, MaxIterations: 12, MaxDRCRuns: 3, WallClock: 5 * time.Minute}
}

func (c Ceilings) withDefaults() Ceilings {
	d := DefaultCeilings()
	if c.MaxTokens <= 0 {
		c.MaxTokens = d.MaxTokens
	}
	if c.MaxToolCalls <= 0 {
		c.MaxToolCalls = d.MaxToolCalls
	}
	if c.MaxIterations <= 0 {
		c.MaxIterations = d.MaxIterations
	}
	if c.MaxDRCRuns <= 0 {
		c.MaxDRCRuns = d.MaxDRCRuns
	}
	if c.WallClock <= 0 {
		c.WallClock = d.WallClock
	}
	return c
}

// Ceiling names which limit ended a run.
type Ceiling string

// Ceilings a run can hit.
const (
	CeilTokens     Ceiling = "tokens"
	CeilToolCalls  Ceiling = "tool_calls"
	CeilIterations Ceiling = "iterations"
	CeilDRCRuns    Ceiling = "drc_runs"
	CeilWallClock  Ceiling = "wall_clock"
)

// CeilingError is returned by the charge that would cross a ceiling. The run must stop and record why.
type CeilingError struct{ Which Ceiling }

func (e *CeilingError) Error() string {
	return "assistant: run stopped: " + string(e.Which) + " ceiling reached"
}

// Meter tracks one run against its ceilings. Safe for concurrent use.
type Meter struct {
	c        Ceilings
	mu       sync.Mutex
	usage    assistant.Usage
	tools    int
	iters    int
	drc      int
	started  time.Time
	deadline time.Time
	now      func() time.Time
}

// NewMeter starts a run's meter and returns a context that expires at the wall-clock ceiling.
func NewMeter(ctx context.Context, c Ceilings) (*Meter, context.Context, context.CancelFunc) {
	c = c.withDefaults()
	m := &Meter{c: c, now: time.Now}
	m.started = m.now()
	m.deadline = m.started.Add(c.WallClock)
	ctx, cancel := context.WithDeadline(ctx, m.deadline)
	return m, ctx, cancel
}

// Expired reports whether the wall-clock ceiling has passed.
func (m *Meter) Expired() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.expired()
}

func (m *Meter) expired() bool { return !m.now().Before(m.deadline) }

// Iteration charges one model round trip; call before each Generate.
func (m *Meter) Iteration() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.expired() {
		return &CeilingError{CeilWallClock}
	}
	if m.iters >= m.c.MaxIterations {
		return &CeilingError{CeilIterations}
	}
	if m.usage.TokensIn+m.usage.TokensOut >= m.c.MaxTokens {
		return &CeilingError{CeilTokens}
	}
	m.iters++
	return nil
}

// AddUsage records a model call's tokens. It never refuses (the tokens are already spent); the next
// Iteration call does if the budget is gone, so the overshoot is at most one model call.
func (m *Meter) AddUsage(u assistant.Usage) {
	m.mu.Lock()
	m.usage = m.usage.Add(u)
	m.mu.Unlock()
}

// ToolCall charges one tool call.
func (m *Meter) ToolCall() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.expired() {
		return &CeilingError{CeilWallClock}
	}
	if m.tools >= m.c.MaxToolCalls {
		return &CeilingError{CeilToolCalls}
	}
	m.tools++
	return nil
}

// DRCRun charges one real DRC run.
func (m *Meter) DRCRun() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.expired() {
		return &CeilingError{CeilWallClock}
	}
	if m.drc >= m.c.MaxDRCRuns {
		return &CeilingError{CeilDRCRuns}
	}
	m.drc++
	return nil
}

// Totals is what a run consumed.
type Totals struct {
	Usage      assistant.Usage
	ToolCalls  int
	Iterations int
	DRCRuns    int
	Wall       time.Duration
}

// Totals returns the run's consumption so far.
func (m *Meter) Totals() Totals {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Totals{Usage: m.usage, ToolCalls: m.tools, Iterations: m.iters, DRCRuns: m.drc, Wall: m.now().Sub(m.started)}
}

// Price is USD per million tokens. Supplied by configuration for the exact provider/model in use.
type Price struct {
	InPerM, OutPerM, CachedInPerM float64
}

// Prices maps Model.ID() to its price. A model not present has an unknown cost, never a default one.
type Prices map[string]Price

// Cost returns the USD cost of u on model, and whether the model is priced. CachedIn tokens are billed at
// CachedInPerM and excluded from the full input rate.
func (p Prices) Cost(model string, u assistant.Usage) (float64, bool) {
	pr, ok := p[model]
	if !ok {
		return 0, false
	}
	fresh := u.TokensIn - u.CachedIn
	if fresh < 0 {
		fresh = 0
	}
	return (float64(fresh)*pr.InPerM + float64(u.CachedIn)*pr.CachedInPerM + float64(u.TokensOut)*pr.OutPerM) / 1e6, true
}

// Gate refusals, checked before a run starts.
var (
	ErrKilled        = errors.New("assistant: disabled by the global kill switch")
	ErrAccountRate   = errors.New("assistant: account token rate limit reached; try again shortly")
	ErrGlobalRate    = errors.New("assistant: platform is busy; try again shortly")
	ErrAccountSpend  = errors.New("assistant: this account's daily assistant spend cap is reached")
	ErrGlobalSpend   = errors.New("assistant: the platform's daily assistant spend cap is reached")
	ErrSpendUnpriced = errors.New("assistant: model has no configured price, so spend caps cannot be enforced")
)

// Limits configure the Gate. Zero means "none configured" for rates (backpressure off) but spend caps
// require a price for the model, so a cap without a price refuses runs rather than silently skipping it.
type Limits struct {
	AccountTokensPerMinute int
	GlobalTokensPerMinute  int
	AccountDailyUSD        float64
	GlobalDailyUSD         float64
}

// Gate is the pre-run admission check: kill switch, token-rate backpressure, spend caps.
type Gate struct {
	lim    Limits
	prices Prices
	killed atomic.Bool

	mu       sync.Mutex
	now      func() time.Time
	acct     map[string]*window
	global   *window
	spendDay string
	spendAcc map[string]float64
	spendAll float64
}

type window struct {
	start time.Time
	used  int
}

// NewGate returns a Gate. killed is the initial kill-switch state (from ASSISTANT_KILL_SWITCH).
func NewGate(lim Limits, prices Prices, killed bool) *Gate {
	g := &Gate{lim: lim, prices: prices, now: time.Now, acct: map[string]*window{}, global: &window{}, spendAcc: map[string]float64{}}
	g.killed.Store(killed)
	return g
}

// SetKilled flips the global kill switch; effective for every run that has not yet been admitted.
func (g *Gate) SetKilled(v bool) { g.killed.Store(v) }

// Killed reports the kill switch.
func (g *Gate) Killed() bool { return g.killed.Load() }

func (w *window) add(now time.Time, n, limit int) bool {
	if now.Sub(w.start) >= time.Minute {
		w.start, w.used = now, 0
	}
	if w.used+n > limit {
		return false
	}
	w.used += n
	return true
}

func (g *Gate) rollDay(now time.Time) {
	day := now.UTC().Format("2006-01-02")
	if day != g.spendDay {
		g.spendDay, g.spendAcc, g.spendAll = day, map[string]float64{}, 0
	}
}

// Admit decides whether account may start a run on model expected to use about estTokens. On success the
// estimate is reserved against the rate windows; call Settle when the run ends.
func (g *Gate) Admit(account, model string, estTokens int) error {
	if g.killed.Load() {
		return ErrKilled
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.rollDay(now)

	if g.lim.AccountDailyUSD > 0 || g.lim.GlobalDailyUSD > 0 {
		if _, priced := g.prices[model]; !priced {
			return ErrSpendUnpriced
		}
		if g.lim.AccountDailyUSD > 0 && g.spendAcc[account] >= g.lim.AccountDailyUSD {
			return ErrAccountSpend
		}
		if g.lim.GlobalDailyUSD > 0 && g.spendAll >= g.lim.GlobalDailyUSD {
			return ErrGlobalSpend
		}
	}
	if g.lim.GlobalTokensPerMinute > 0 && !g.global.add(now, estTokens, g.lim.GlobalTokensPerMinute) {
		return ErrGlobalRate
	}
	if g.lim.AccountTokensPerMinute > 0 {
		w := g.acct[account]
		if w == nil {
			w = &window{}
			g.acct[account] = w
		}
		if !w.add(now, estTokens, g.lim.AccountTokensPerMinute) {
			if g.lim.GlobalTokensPerMinute > 0 {
				g.global.used -= estTokens // give back the global reservation made above
			}
			return ErrAccountRate
		}
	}
	return nil
}

// Settle records a finished run's real cost against the daily spend, and trues up the rate windows
// (reserved is the estimate passed to Admit; actual is the tokens really used).
func (g *Gate) Settle(account, model string, reserved int, actual assistant.Usage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.rollDay(now)
	delta := actual.TokensIn + actual.TokensOut - reserved
	if w := g.acct[account]; w != nil {
		w.used = max(0, w.used+delta)
	}
	g.global.used = max(0, g.global.used+delta)
	if cost, ok := g.prices.Cost(model, actual); ok {
		g.spendAcc[account] += cost
		g.spendAll += cost
	}
}

// Spent returns today's recorded spend for account and platform-wide (USD).
func (g *Gate) Spent(account string) (acct, all float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rollDay(g.now())
	return g.spendAcc[account], g.spendAll
}

// String implements fmt.Stringer for logs (never includes account ids or keys).
func (c Ceilings) String() string {
	return fmt.Sprintf("tokens=%d tools=%d iters=%d drc=%d wall=%s", c.MaxTokens, c.MaxToolCalls, c.MaxIterations, c.MaxDRCRuns, c.WallClock)
}
