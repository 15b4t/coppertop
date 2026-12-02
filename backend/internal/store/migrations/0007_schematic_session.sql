-- Phase 3 slice 2 (schematic authoring, the original planning notes): gives a
-- project's schematic its own live-editing session infrastructure,
-- independent of the board's -- a project's .kicad_pcb and .kicad_sch are
-- two separate documents that must each hold their own write lease and
-- their own command-log/revision history, not share the board's (a user
-- editing the board and the schematic at the same time must not fight over
-- one lease row, and undo/redo history for one document must never mix
-- with the other's).

-- Mirrors projects.write_lease_session_id/write_lease_expires_at
-- (0001_init.sql) exactly, scoped to the schematic document.
ALTER TABLE projects ADD COLUMN sch_write_lease_session_id TEXT;
ALTER TABLE projects ADD COLUMN sch_write_lease_expires_at TIMESTAMPTZ;

-- Mirrors session_commands (0001_init.sql, extended by 0003 with
-- doc_version) exactly, scoped to the schematic document's own command
-- log -- a separate table, not a shared one with a kind column, since
-- (project_id, seq) must independently restart from 1 for each document's
-- own history.
CREATE TABLE schematic_commands (
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL,
    action      TEXT NOT NULL,
    target_uuid UUID,
    params_json JSONB NOT NULL,
    doc_version BIGINT NOT NULL,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, seq)
);

CREATE INDEX schematic_commands_project_id_applied_at_idx
    ON schematic_commands (project_id, applied_at);

-- No schematic_revisions table (deliberately, not an oversight): unlike the
-- board side, this slice keeps 0006's single-current-blob model
-- (sch_uri/sch_bytes on `projects`) even once a live editing session can
-- write to it -- SAVE reserves quota, writes a new content-addressed blob
-- (store.BlobStore, so the previous blob is never overwritten in place),
-- updates sch_uri/sch_bytes, then releases the old blob's ref-count, the
-- same non-destructive discipline the upload path (schematic.go) already
-- uses. What a `revisions` table adds beyond that is browsing/downloading
-- PAST revisions, which nothing in this slice's own scope needs yet; add
-- schematic_revisions in a later slice if that becomes a real requirement,
-- rather than building it now on spec.
