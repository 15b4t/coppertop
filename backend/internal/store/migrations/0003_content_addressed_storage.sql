-- Phase 2 architecture Δ2: content-addressed storage + event-sourced
-- revisions, fixing two measured Phase 1 storage-efficiency problems (no
-- dedup across identical whole-file content, and a full near-duplicate
-- copy written on every save even though a mutation only touches a few
-- lines). See docs/architecture/phase_02.md Δ2.

-- Content-addressed blob storage: two projects, or two saves of the same
-- project, with byte-identical content share one stored blob, reference-
-- counted so it can be garbage-collected once nothing references it.
CREATE TABLE blob_refs (
    sha256     TEXT PRIMARY KEY,
    ref_count  INTEGER NOT NULL DEFAULT 0,
    bytes      BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Event-sourced revisions: a revision row becomes a marker describing what
-- the file looked like at a given doc_version (verified against the
-- recorded sha256 on reconstruction), not a permanent pointer to a full
-- stored copy. `uri` is now nullable: populated only for a project's
-- current checkpoint (the single most recent revision, kept as a real
-- stored blob to bound replay cost -- Δ2's "always cache the latest
-- reconstructed file" policy), and null for every earlier, superseded
-- revision, which is reconstructed on demand by replaying session_commands
-- from the source. file_role anticipates the multi-file project directory
-- model (.kicad_pro/.kicad_sch/.kicad_pcb) landing in a later migration;
-- every existing and new row is 'pcb' until that lands.
ALTER TABLE revisions ALTER COLUMN uri DROP NOT NULL;
ALTER TABLE revisions ADD COLUMN file_role TEXT NOT NULL DEFAULT 'pcb';

-- session_commands gains an explicit doc_version per row so "reconstruct
-- the state as of doc_version D" is a precise query (WHERE doc_version <=
-- D), rather than relying on `seq` ordering -- seq is a per-connection
-- counter (§6.4) and this project's own docs do not guarantee it forms a
-- single unbroken 1..N sequence across reconnects, so it is not a safe
-- basis for data-integrity-critical reconstruction. Backfilled for
-- existing rows via ROW_NUMBER() per project in seq order, which is exactly
-- right because every applied command (Apply/Undo/Redo, session.go) increments
-- DocVersion by precisely 1, uniformly, with no gaps.
ALTER TABLE session_commands ADD COLUMN doc_version BIGINT;

UPDATE session_commands sc
SET doc_version = ranked.rn
FROM (
    SELECT project_id, seq, ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY seq) AS rn
    FROM session_commands
) ranked
WHERE sc.project_id = ranked.project_id AND sc.seq = ranked.seq;

ALTER TABLE session_commands ALTER COLUMN doc_version SET NOT NULL;

-- No separate "current checkpoint" column on projects: the checkpoint is
-- simply whichever revisions row has a non-null uri (by construction, at
-- most one per project -- the application layer nulls out the previous
-- checkpoint's uri whenever a new one is written). One less piece of
-- denormalized state to keep in sync.
