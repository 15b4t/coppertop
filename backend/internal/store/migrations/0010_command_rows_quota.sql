-- ISS-10 (tmp/planning/session_commands_pruning_task.md §1): QuotaStore
-- (0002_accounts.sql) only ever charges an account for storage_bytes_used
-- (revision blobs) and project_count -- nothing counts a project's
-- session_commands/schematic_commands row growth against any account
-- limit, so a heavily-edited project accrues unbounded, unbilled Postgres
-- storage. This migration adds the counter only; it does not add
-- enforcement (no quota check reads this column yet, mirroring how
-- storage_bytes_used/project_count originally landed before their own
-- Reserve* checks existed) and it does not touch the separate, still-open
-- plan-tier retention-policy question (storage_design_proposal.md §6).
ALTER TABLE accounts ADD COLUMN command_rows_used BIGINT NOT NULL DEFAULT 0;

-- Backfill pre-existing accounts' historical command-log row counts.
-- Verified cheap against the real dev database before writing this: 247
-- session_commands rows + 152 schematic_commands rows total, across 2626
-- projects and 3221 accounts -- a full-table aggregate over hundreds of
-- rows, not millions, so a one-time backfill is worth doing rather than
-- disclosing a gap for pre-existing rows.
WITH per_project_counts AS (
    SELECT project_id, COUNT(*) AS n FROM session_commands GROUP BY project_id
    UNION ALL
    SELECT project_id, COUNT(*) AS n FROM schematic_commands GROUP BY project_id
),
per_account_totals AS (
    SELECT p.account_id AS account_id, SUM(c.n) AS total
    FROM per_project_counts c
    JOIN projects p ON p.id = c.project_id
    GROUP BY p.account_id
)
UPDATE accounts a
SET command_rows_used = t.total
FROM per_account_totals t
WHERE a.id = t.account_id;
