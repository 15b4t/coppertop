-- Phase 6 Track A4: one row per assistant run, for cost accounting and (later) the eval harness. Deliberately
-- holds no prompt text, board data or model output: only counts, ids and the outcome (agent contract 3.10).
-- cost_usd is NULL when the model has no configured price (unknown, never a default).
CREATE TABLE assistant_runs (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id           UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    project_id           UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind                 TEXT NOT NULL,
    model                TEXT NOT NULL,
    started_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    wall_ms              BIGINT NOT NULL,
    tokens_in            INTEGER NOT NULL,
    tokens_out           INTEGER NOT NULL,
    tokens_cached        INTEGER NOT NULL DEFAULT 0,
    tool_calls           INTEGER NOT NULL,
    iterations           INTEGER NOT NULL,
    drc_runs             INTEGER NOT NULL DEFAULT 0,
    cost_usd             NUMERIC(12,6),
    outcome              TEXT NOT NULL,
    stop_reason          TEXT NOT NULL DEFAULT '',
    base_doc_version     BIGINT,
    violations_before    INTEGER,
    violations_cleared   INTEGER,
    violations_introduced INTEGER
);
CREATE INDEX assistant_runs_account_started ON assistant_runs (account_id, started_at DESC);
