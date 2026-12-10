-- A project's one public intake form (ADR 0300). site is its 128-bit random address while it is on and '' while it is
-- off. No form exists yet, so nothing to backfill.
CREATE TABLE IF NOT EXISTS intake_forms (
    project_id TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    site       TEXT    NOT NULL DEFAULT '',
    title      TEXT    NOT NULL,
    updated_by TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
) WITHOUT ROWID;
-- Serves a stranger's lookup by address, and keeps one address to one form.
CREATE UNIQUE INDEX IF NOT EXISTS idx_intake_forms_site ON intake_forms(site) WHERE site <> '';
