package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
)

func ceil(t *testing.T, err error, want Ceiling) {
	t.Helper()
	var ce *CeilingError
	if !errors.As(err, &ce) || ce.Which != want {
		t.Fatalf("want %s ceiling, got %v", want, err)
	}
}

func TestIterationToolDRCCeilings(t *testing.T) {
	m, _, cancel := NewMeter(context.Background(), Ceilings{MaxIterations: 2, MaxToolCalls: 1, MaxDRCRuns: 1})
	defer cancel()
	for i := 0; i < 2; i++ {
		if err := m.Iteration(); err != nil {
			t.Fatal(err)
		}
	}
	ceil(t, m.Iteration(), CeilIterations)
	if err := m.ToolCall(); err != nil {
		t.Fatal(err)
	}
	ceil(t, m.ToolCall(), CeilToolCalls)
	if err := m.DRCRun(); err != nil {
		t.Fatal(err)
	}
	ceil(t, m.DRCRun(), CeilDRCRuns)
	if tt := m.Totals(); tt.Iterations != 2 || tt.ToolCalls != 1 || tt.DRCRuns != 1 {
		t.Fatalf("totals %+v", tt)
	}
}

func TestTokenCeilingStopsNextIterationNotCurrent(t *testing.T) {
	m, _, cancel := NewMeter(context.Background(), Ceilings{MaxTokens: 100})
	defer cancel()
	if err := m.Iteration(); err != nil {
		t.Fatal(err)
	}
	m.AddUsage(assistant.Usage{TokensIn: 90, TokensOut: 30}) // overshoot already spent
	ceil(t, m.Iteration(), CeilTokens)
}

func TestWallClockCancelsContextAndRefuses(t *testing.T) {
	m, ctx, cancel := NewMeter(context.Background(), Ceilings{WallClock: 20 * time.Millisecond})
	defer cancel()
	<-ctx.Done()
	ceil(t, m.Iteration(), CeilWallClock)
	ceil(t, m.ToolCall(), CeilWallClock)
	ceil(t, m.DRCRun(), CeilWallClock)
}

func TestDefaultsApplyForZeroValues(t *testing.T) {
	m, _, cancel := NewMeter(context.Background(), Ceilings{})
	defer cancel()
	for i := 0; i < DefaultCeilings().MaxIterations; i++ {
		if err := m.Iteration(); err != nil {
			t.Fatal(err)
		}
	}
	ceil(t, m.Iteration(), CeilIterations)
}

func TestCostKnownAndUnknown(t *testing.T) {
	p := Prices{"x/y": {InPerM: 1, OutPerM: 4, CachedInPerM: 0.25}}
	c, ok := p.Cost("x/y", assistant.Usage{TokensIn: 1_000_000, TokensOut: 500_000, CachedIn: 400_000})
	// fresh 600k*1 + cached 400k*0.25 + out 500k*4 = 0.6 + 0.1 + 2.0
	if !ok || c < 2.6999 || c > 2.7001 {
		t.Fatalf("cost %v ok=%v", c, ok)
	}
	if _, ok := p.Cost("other/model", assistant.Usage{TokensIn: 1}); ok {
		t.Fatal("unpriced model must report unknown cost, not a default")
	}
}

func TestKillSwitch(t *testing.T) {
	g := NewGate(Limits{}, nil, false)
	if err := g.Admit("a", "m", 10); err != nil {
		t.Fatal(err)
	}
	g.SetKilled(true)
	if err := g.Admit("a", "m", 10); !errors.Is(err, ErrKilled) {
		t.Fatalf("want ErrKilled, got %v", err)
	}
	if !NewGate(Limits{}, nil, true).Killed() {
		t.Fatal("initial kill state ignored")
	}
}

func TestRateBackpressurePerAccountAndGlobal(t *testing.T) {
	g := NewGate(Limits{AccountTokensPerMinute: 100, GlobalTokensPerMinute: 150}, nil, false)
	now := time.Now()
	g.now = func() time.Time { return now }
	if err := g.Admit("a", "m", 100); err != nil {
		t.Fatal(err)
	}
	if err := g.Admit("a", "m", 1); !errors.Is(err, ErrAccountRate) {
		t.Fatalf("account rate: %v", err)
	}
	if err := g.Admit("b", "m", 60); !errors.Is(err, ErrGlobalRate) {
		t.Fatalf("global rate (100+60>150): %v", err)
	}
	if err := g.Admit("b", "m", 50); err != nil {
		t.Fatalf("b within global: %v", err) // account-denied reservation must not have leaked into global
	}
	now = now.Add(61 * time.Second)
	if err := g.Admit("a", "m", 100); err != nil {
		t.Fatalf("window should have reset: %v", err)
	}
}

func TestSpendCapsNeedPriceAndRollDaily(t *testing.T) {
	prices := Prices{"p/m": {InPerM: 10, OutPerM: 10}}
	g := NewGate(Limits{AccountDailyUSD: 1, GlobalDailyUSD: 1.5}, prices, false)
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }

	if err := g.Admit("a", "unpriced/model", 1); !errors.Is(err, ErrSpendUnpriced) {
		t.Fatalf("a cap with no price must refuse, got %v", err)
	}
	if err := g.Admit("a", "p/m", 1); err != nil {
		t.Fatal(err)
	}
	g.Settle("a", "p/m", 1, assistant.Usage{TokensIn: 100_000}) // $1.00
	if err := g.Admit("a", "p/m", 1); !errors.Is(err, ErrAccountSpend) {
		t.Fatalf("account cap: %v", err)
	}
	g.Settle("b", "p/m", 0, assistant.Usage{TokensIn: 60_000}) // +$0.60 -> global 1.6
	if err := g.Admit("c", "p/m", 1); !errors.Is(err, ErrGlobalSpend) {
		t.Fatalf("global cap: %v", err)
	}
	if a, all := g.Spent("a"); a != 1 || all < 1.59 {
		t.Fatalf("spent %v %v", a, all)
	}
	now = now.Add(24 * time.Hour)
	if err := g.Admit("a", "p/m", 1); err != nil {
		t.Fatalf("new UTC day should reset spend: %v", err)
	}
}

func TestSettleTruesUpRateWindow(t *testing.T) {
	g := NewGate(Limits{AccountTokensPerMinute: 100}, nil, false)
	now := time.Now()
	g.now = func() time.Time { return now }
	if err := g.Admit("a", "m", 100); err != nil {
		t.Fatal(err)
	}
	g.Settle("a", "m", 100, assistant.Usage{TokensIn: 10, TokensOut: 10}) // used far less than reserved
	if err := g.Admit("a", "m", 80); err != nil {
		t.Fatalf("unused reservation should be returned: %v", err)
	}
}
