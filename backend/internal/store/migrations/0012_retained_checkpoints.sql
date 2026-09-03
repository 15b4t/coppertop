ALTER TABLE revisions ADD COLUMN retained BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE revisions ADD COLUMN command_id BIGINT;
ALTER TABLE revisions ADD COLUMN engine_versions JSONB NOT NULL DEFAULT '{}'::jsonb;

-- Every existing project's one live checkpoint (uri IS NOT NULL, at most one
-- per project by construction) becomes retained -- this costs nothing (the
-- blob already exists) and immediately gives every existing project a prune
-- floor at its current state, per storage_design_proposal.md §8 step 3.
-- command_id is backfilled from the highest logged command at or before
-- that checkpoint's doc_version; engine_versions is deliberately left at
-- the default {} for backfilled rows (unknown/legacy -- this is treated
-- the same as "matches current version" by the existing ISS-05 replay-gate
-- logic for rows with no zone_fill extension, so it introduces no false
-- version-boundary refusal).
UPDATE revisions r
SET retained = true,
    command_id = COALESCE((
        SELECT MAX(sc.command_id) FROM session_commands sc
        WHERE sc.project_id = r.project_id AND sc.doc_version <= r.doc_version
    ), 0)
WHERE r.uri IS NOT NULL;
