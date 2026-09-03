-- ISS-01 (architecture review): session_commands and schematic_commands
-- both currently use PRIMARY KEY (project_id, seq), where seq is a
-- per-*connection*, client-assigned, in-memory counter
-- (frontend/src/engine/protocol.ts's ProtocolClient.seq, restarts at 1 on
-- every fresh connection). A reconnect hands the client a fresh counter, so
-- a genuinely new command can arrive with a seq value the *original*
-- connection already used and logged for this project, colliding with the
-- Postgres primary key (this is exactly the failure RELOAD, router.go's own
-- HandleMessage doc comment, was built to dodge by never reconnecting --
-- the underlying identity conflation was never fixed until now).
--
-- The fix: command_id is a server-assigned, globally auto-incrementing
-- (BIGSERIAL) identity, independent of the client-supplied seq. It is
-- monotonic per project (and, incidentally, globally) simply because every
-- row -- across every project -- draws from the same one sequence per
-- table; nothing about this schema requires or relies on it being
-- contiguous *within* a single project. Each table keeps its own separate
-- sequence (session_commands_command_id_seq / schematic_commands_command_id_seq
-- via each table's own BIGSERIAL column) rather than sharing one sequence
-- across both tables -- these are two independent document logs (0007's own
-- comment on why schematic_commands is a separate table at all), so there
-- is no reason to couple their id spaces.
--
-- Once command_id exists, seq no longer needs -- or gets -- a uniqueness
-- constraint at the database layer: idempotency stays exactly as
-- (project_id, seq)'s in-memory counterpart already is, connState.lastSeq /
-- schConnState.lastSeq (router.go / schematic_router.go), tracked per live
-- Conn, unchanged by this migration. A reconnecting client restarting its
-- own seq counter at 1 now just inserts a new row with a fresh command_id;
-- nothing keys off (project_id, seq) being unique any more.

-- ---- session_commands ----

-- BIGSERIAL only auto-populates *new* inserts; existing rows get NULL
-- (well, actually they'd get the next several sequence values assigned in
-- an order this ALTER TABLE does not guarantee matches (project_id, seq)
-- order) -- backfill explicitly below so pre-existing rows are numbered in
-- their current, real (project_id, seq) order instead of whatever order
-- Postgres happened to visit them in during the ALTER.
ALTER TABLE session_commands ADD COLUMN command_id BIGSERIAL;

UPDATE session_commands sc
SET command_id = ranked.rn
FROM (
    SELECT project_id, seq, ROW_NUMBER() OVER (ORDER BY project_id, seq) AS rn
    FROM session_commands
) ranked
WHERE sc.project_id = ranked.project_id AND sc.seq = ranked.seq;

-- Move the sequence's next value past the highest backfilled id, so the
-- very next real INSERT (via BIGSERIAL's own nextval() default) can't
-- collide with a value just assigned above.
SELECT setval(
    pg_get_serial_sequence('session_commands', 'command_id'),
    COALESCE((SELECT MAX(command_id) FROM session_commands), 0) + 1,
    false
);

ALTER TABLE session_commands DROP CONSTRAINT session_commands_pkey;
ALTER TABLE session_commands ALTER COLUMN command_id SET NOT NULL;
ALTER TABLE session_commands ADD PRIMARY KEY (command_id);

-- Fetch/FetchUpTo (commandlog.go) now `WHERE project_id = $1 ORDER BY
-- command_id` -- this is the index that makes that an index scan instead of
-- a sort over a full per-project sequential scan. The existing
-- (project_id, applied_at) index doesn't serve an ORDER BY command_id scan.
CREATE INDEX session_commands_project_id_command_id_idx
    ON session_commands (project_id, command_id);

-- MaxSeq (commandlog.go) still does `SELECT MAX(seq) WHERE project_id = $1`
-- -- with (project_id, seq) no longer the primary key (and so no longer
-- indexed at all), this needs its own plain, non-unique index to stay an
-- index scan rather than degrading to a sequential scan.
CREATE INDEX session_commands_project_id_seq_idx
    ON session_commands (project_id, seq);

-- ---- schematic_commands (identical treatment) ----

ALTER TABLE schematic_commands ADD COLUMN command_id BIGSERIAL;

UPDATE schematic_commands sc
SET command_id = ranked.rn
FROM (
    SELECT project_id, seq, ROW_NUMBER() OVER (ORDER BY project_id, seq) AS rn
    FROM schematic_commands
) ranked
WHERE sc.project_id = ranked.project_id AND sc.seq = ranked.seq;

SELECT setval(
    pg_get_serial_sequence('schematic_commands', 'command_id'),
    COALESCE((SELECT MAX(command_id) FROM schematic_commands), 0) + 1,
    false
);

ALTER TABLE schematic_commands DROP CONSTRAINT schematic_commands_pkey;
ALTER TABLE schematic_commands ALTER COLUMN command_id SET NOT NULL;
ALTER TABLE schematic_commands ADD PRIMARY KEY (command_id);

CREATE INDEX schematic_commands_project_id_command_id_idx
    ON schematic_commands (project_id, command_id);

CREATE INDEX schematic_commands_project_id_seq_idx
    ON schematic_commands (project_id, seq);
