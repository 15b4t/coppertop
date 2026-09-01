-- Cross-platform import (MVP v2 Pillar 2, tmp/planning/MVP_ROADMAP_V2.md
-- §4.1): a project created by importing a foreign CAD file (EasyEDA to
-- start) has a real .kicad_pcb at source_uri -- the converted output, which
-- is what routerFor (cmd/server/registry.go) loads and every existing
-- session/save/DRC/export path already understands unmodified -- plus this
-- second, independent record of the original foreign file, mirroring
-- 0005/0006's own nullable-column-pair shape rather than inventing a new
-- one. NULL import_format means "not an import" (the overwhelming majority
-- of projects), not "unknown format."
--
-- import_source_uri/import_source_bytes are read-only forever, the same
-- "never overwrite the uploaded source file" guarantee source_uri itself
-- gets (CLAUDE.md non-negotiable #2) -- there is no code path that writes
-- to them after project creation. import_fidelity_report is a JSON blob
-- (view.BoardLoadMeta's own Warnings plus post-conversion structural
-- counts, cmd/server/import.go) captured once at import time so the UI can
-- show it again later, not just in the immediate post-import response.
ALTER TABLE projects ADD COLUMN import_format TEXT;
ALTER TABLE projects ADD COLUMN import_source_uri TEXT;
ALTER TABLE projects ADD COLUMN import_source_bytes BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN import_fidelity_report JSONB;
