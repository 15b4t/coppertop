-- Phase 1 schema: projects, revisions, session_commands.
-- See docs/architecture_phase_01.md §3, §5.4, §5.6, §7.4.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE projects (
    id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                   TEXT NOT NULL,
    source_uri             TEXT NOT NULL,
    kicad_version          TEXT NOT NULL,
    generator              TEXT NOT NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    write_lease_session_id TEXT,
    write_lease_expires_at TIMESTAMPTZ
);

CREATE TABLE revisions (
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    n           INTEGER NOT NULL,
    uri         TEXT NOT NULL,
    doc_version BIGINT NOT NULL,
    bytes       BIGINT NOT NULL,
    sha256      TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, n)
);

CREATE TABLE session_commands (
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL,
    action      TEXT NOT NULL,
    target_uuid UUID,
    params_json JSONB NOT NULL,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, seq)
);

CREATE INDEX session_commands_project_id_applied_at_idx
    ON session_commands (project_id, applied_at);
