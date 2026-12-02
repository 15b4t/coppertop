-- Phase 2 §4.1/§5.5 (R-ACC): real accounts replacing the Phase 1 dev-user
-- stub. See the original planning notes Δ5 and the original planning notes §5.5.

CREATE TABLE accounts (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email               TEXT NOT NULL UNIQUE,
    password_hash       TEXT NOT NULL,
    email_verified_at   TIMESTAMPTZ,
    -- Defaults are placeholders pending a real product decision on tiering;
    -- tracked as an open question, not a guessed-final value.
    storage_bytes_used  BIGINT NOT NULL DEFAULT 0,
    storage_quota_bytes BIGINT NOT NULL DEFAULT 1073741824, -- 1 GiB
    project_count       INTEGER NOT NULL DEFAULT 0,
    project_count_limit INTEGER NOT NULL DEFAULT 50,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Session tokens are bearer secrets: only a SHA-256 hash is ever persisted,
-- matching how the raw token is never recoverable from the DB even by a
-- read of this table (same discipline as email_verifications/password_resets
-- below).
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX sessions_account_id_idx ON sessions (account_id);

CREATE TABLE email_verifications (
    token_hash  TEXT PRIMARY KEY,
    account_id  UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ
);

CREATE TABLE password_resets (
    token_hash  TEXT PRIMARY KEY,
    account_id  UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ
);

-- Tenant isolation (R-ACC-4, S2-6): every project belongs to exactly one
-- account from this point on. Added nullable, backfilled onto a placeholder
-- "legacy dev data" account (pre-account-system projects have no real owner
-- to attribute them to), then tightened to NOT NULL -- a real backfill
-- shape, not a destructive reset of whatever rows already exist.
ALTER TABLE projects ADD COLUMN account_id UUID REFERENCES accounts(id) ON DELETE CASCADE;

INSERT INTO accounts (id, email, password_hash, email_verified_at)
VALUES (
    '00000000-0000-0000-0000-000000000000',
    'legacy-dev-data@local.invalid',
    -- Not a valid bcrypt hash: this account can never log in. It exists
    -- only to be a foreign-key target for pre-existing rows and for test
    -- fixtures elsewhere in the codebase that insert a project row directly
    -- and don't (yet) exercise real per-account ownership.
    'unusable',
    now()
)
ON CONFLICT (id) DO NOTHING;

UPDATE projects SET account_id = '00000000-0000-0000-0000-000000000000' WHERE account_id IS NULL;

ALTER TABLE projects
    ALTER COLUMN account_id SET NOT NULL,
    ALTER COLUMN account_id SET DEFAULT '00000000-0000-0000-0000-000000000000';

CREATE INDEX projects_account_id_idx ON projects (account_id);
