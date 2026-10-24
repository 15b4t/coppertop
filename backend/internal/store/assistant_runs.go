package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AssistantRun is one finished assistant run (Phase 6 A4). CostUSD is nil when the model was unpriced.
// Nullable counters are nil for runs that never ran DRC (analysis-only runs).
type AssistantRun struct {
	AccountID, ProjectID string
	Kind                 string // "analysis" | "proposal"
	Model                string
	StartedAt            time.Time
	WallMS               int64
	TokensIn, TokensOut  int
	TokensCached         int
	ToolCalls            int
	Iterations           int
	DRCRuns              int
	CostUSD              *float64
	Outcome              string
	StopReason           string
	BaseDocVersion       *int64
	ViolationsBefore     *int
	ViolationsCleared    *int
	ViolationsIntroduced *int
}

// AssistantRunStore persists AssistantRun rows.
type AssistantRunStore struct{ db DBTX }

// NewAssistantRunStore wraps an existing pool.
func NewAssistantRunStore(pool *pgxpool.Pool) *AssistantRunStore { return &AssistantRunStore{db: pool} }

// Insert records a finished run and returns its id.
func (s *AssistantRunStore) Insert(ctx context.Context, r AssistantRun) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `
		INSERT INTO assistant_runs (account_id, project_id, kind, model, started_at, wall_ms, tokens_in, tokens_out,
			tokens_cached, tool_calls, iterations, drc_runs, cost_usd, outcome, stop_reason, base_doc_version,
			violations_before, violations_cleared, violations_introduced)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		RETURNING id`,
		r.AccountID, r.ProjectID, r.Kind, r.Model, r.StartedAt, r.WallMS, r.TokensIn, r.TokensOut, r.TokensCached,
		r.ToolCalls, r.Iterations, r.DRCRuns, r.CostUSD, r.Outcome, r.StopReason, r.BaseDocVersion,
		r.ViolationsBefore, r.ViolationsCleared, r.ViolationsIntroduced).Scan(&id)
	return id, err
}

// SpendSince sums the known cost of account's runs since t (unpriced runs contribute nothing and are counted
// separately so a caller can tell the sum is a lower bound).
func (s *AssistantRunStore) SpendSince(ctx context.Context, accountID string, t time.Time) (usd float64, unpriced int, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_usd), 0)::float8, COUNT(*) FILTER (WHERE cost_usd IS NULL)
		FROM assistant_runs WHERE account_id = $1 AND started_at >= $2`, accountID, t).Scan(&usd, &unpriced)
	return usd, unpriced, err
}
