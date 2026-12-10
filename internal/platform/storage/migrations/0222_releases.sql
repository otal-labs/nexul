-- A release is a named, dated group of tickets a project owns (ADR 0254); notes_doc_id is the doc its tickets were listed
-- into, '' until then. Tickets from any project of its workspace join it, each reader seeing only the ones they may open.
CREATE TABLE IF NOT EXISTS releases (
    id           TEXT    PRIMARY KEY,
    project_id   TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    released_on  TEXT    NOT NULL DEFAULT '',
    state        TEXT    NOT NULL DEFAULT 'planned',
    notes_doc_id TEXT    NOT NULL DEFAULT '',
    archived     INTEGER NOT NULL DEFAULT 0,
    created_by   TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);
-- Serves PageReleases (a project's live or archived releases, newest first) and the cascade when a project is deleted.
CREATE INDEX IF NOT EXISTS idx_releases_project ON releases(project_id, archived, created_at, id);

-- One release per ticket; a ticket's deletion takes its row, a release's deletion with its project takes every row.
CREATE TABLE IF NOT EXISTS release_tickets (
    ticket_id  TEXT    PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    release_id TEXT    NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    added_at   INTEGER NOT NULL
);
-- Serves the ticket list's release filter and the cascade when a release is deleted.
CREATE INDEX IF NOT EXISTS idx_release_tickets_release ON release_tickets(release_id, ticket_id);
