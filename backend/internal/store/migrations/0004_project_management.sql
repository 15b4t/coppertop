-- Phase 2 §4.1/§5.5 (R-ACC-2): project management -- archive is reversible
-- (unlike delete), so it's a timestamp column, not a boolean, matching
-- email_verified_at/consumed_at's own "null means not yet, timestamp means
-- when" convention elsewhere in this schema.
ALTER TABLE projects ADD COLUMN archived_at TIMESTAMPTZ;

-- Recorded at upload time so DELETE can release exactly the right number of
-- quota bytes for the source blob without re-reading it (revisions.bytes
-- already plays the same role for each checkpoint).
ALTER TABLE projects ADD COLUMN source_bytes BIGINT NOT NULL DEFAULT 0;
