-- A project's public status page (ADR 0270): what an Owner chose to show strangers. site is the page's 128-bit random
-- address while it is public and '' while it is off; version moves on every change, so the page's cached read follows.
-- No page exists yet, so nothing to backfill.
CREATE TABLE IF NOT EXISTS status_pages (
    project_id TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    site       TEXT    NOT NULL DEFAULT '',
    title      TEXT    NOT NULL,
    version    INTEGER NOT NULL DEFAULT 1,
    updated_by TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
) WITHOUT ROWID;
-- Serves a stranger's lookup by address, and keeps one address to one page.
CREATE UNIQUE INDEX IF NOT EXISTS idx_status_pages_site ON status_pages(site) WHERE site <> '';

-- The stacks a page lists, each under the name an Owner typed for strangers; a deleted stack leaves the page.
CREATE TABLE IF NOT EXISTS status_page_stacks (
    project_id TEXT    NOT NULL REFERENCES status_pages(project_id) ON DELETE CASCADE,
    stack_id   TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    position   INTEGER NOT NULL,
    PRIMARY KEY (project_id, stack_id)
) WITHOUT ROWID;

-- The one-line summary an Owner wrote for an incident, by the id of the stretch that opened it.
CREATE TABLE IF NOT EXISTS status_page_notes (
    project_id  TEXT    NOT NULL REFERENCES status_pages(project_id) ON DELETE CASCADE,
    incident_id TEXT    NOT NULL,
    summary     TEXT    NOT NULL,
    updated_by  TEXT    NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (project_id, incident_id)
) WITHOUT ROWID;

-- A check's closed episodes: the open one lives on its row in stack_checks, which forgets it once it ends. Earlier
-- episodes were never kept, so nothing to backfill. It outlives the check, so a removed check's past stays.
CREATE TABLE IF NOT EXISTS stack_check_episodes (
    id         TEXT    PRIMARY KEY,
    check_id   TEXT    NOT NULL,
    stack_id   TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    ended_at   INTEGER NOT NULL
);
-- Serve a status page's stretches per listed stack, open (ended_at NULL) or ended since its window opened.
CREATE INDEX IF NOT EXISTS idx_stack_check_episodes_ended ON stack_check_episodes(stack_id, ended_at);
CREATE INDEX IF NOT EXISTS idx_service_outages_stack_ended ON service_outages(stack_id, ended_at);

-- A listed stack leaving the page, by a save or by the stack's delete, moves the page's version, so its cached read
-- drops the stack's display name on the next request.
CREATE TRIGGER IF NOT EXISTS status_page_stack_removed AFTER DELETE ON status_page_stacks
BEGIN
    UPDATE status_pages SET version = version + 1 WHERE project_id = OLD.project_id;
END;
