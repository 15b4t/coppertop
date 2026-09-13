-- QA-2: the dashboard's featured project was ordered by created_at, so a
-- project opened yesterday stayed buried behind one merely created five
-- minutes ago. NULL means "never opened since creation" (same convention as
-- archived_at/email_verified_at elsewhere in this schema), not "opened at
-- the epoch" -- handleListProjects falls back to created_at for those rows.
ALTER TABLE projects ADD COLUMN last_opened_at TIMESTAMPTZ;
