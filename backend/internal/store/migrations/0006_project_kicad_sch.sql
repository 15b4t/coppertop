-- Phase 3 slice 1 (render-only schematic viewer, the original planning notes): a
-- schematic file gets its own nullable column-pair on `projects`, mirroring
-- migration 0005_project_kicad_pro.sql's shape exactly rather than
-- source_uri's -- a .kicad_sch is a second, independent project file, not
-- routed through the board's WS/session/revision machinery. sch_uri is a
-- content-addressed blob key (store.BlobKey/ParseBlobKey), nullable because
-- most existing projects have no schematic at all -- NULL means "not yet
-- associated," not "empty file." sch_bytes mirrors source_bytes/pro_bytes's
-- role: recorded at write time so a project delete releases exactly the
-- right quota bytes without re-reading the blob.
--
-- sch_kicad_version/sch_generator mirror the existing kicad_version/
-- generator columns (0001_init.sql), read once at upload time from the
-- file's own (version ...)/(generator ...) atoms -- needed because a
-- schematic has its own version allowlist (internal/kicad's schematic
-- allowlist, separate from the board's), so write-access for the schematic
-- must be determined independently of the board's kicad_version.
--
-- Deliberately NOT revisioned (no schematic row in `revisions` yet), same
-- disclosed narrowing as 0005's own comment: this slice is read-only (parse,
-- store as the one current blob, render), so per-revision schematic history
-- is out of scope until an authoring slice needs it.
ALTER TABLE projects ADD COLUMN sch_uri TEXT;
ALTER TABLE projects ADD COLUMN sch_bytes BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN sch_kicad_version TEXT;
ALTER TABLE projects ADD COLUMN sch_generator TEXT;
