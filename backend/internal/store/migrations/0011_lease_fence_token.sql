-- ISS-09: the write lease has a TTL (leaseTTL, cmd/server/registry.go) but
-- no monotonic token distinguishing "this Acquire call" from a later one --
-- a delayed/reordered network packet from a session that already lost the
-- lease could in principle still be processed as current, since the TTL
-- alone only bounds how long a stale lease can be believed, not whether one
-- specific stale message gets rejected once a newer lease exists. One
-- fence_token per lease, mirroring the existing
-- write_lease_session_id/sch_write_lease_session_id pairing (0001_init.sql,
-- 0007_schematic_session.sql).
ALTER TABLE projects ADD COLUMN fence_token BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN sch_fence_token BIGINT NOT NULL DEFAULT 0;
