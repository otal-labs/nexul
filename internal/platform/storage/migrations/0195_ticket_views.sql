-- A saved view is a named board filter in one project, its owner's alone until shared with the project (ADR 0222).
-- It holds the filter, never tickets, so opening one reads only what the viewer may open.
CREATE TABLE IF NOT EXISTS ticket_views (
    id         TEXT    PRIMARY KEY,
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    owner_id   TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    shared     INTEGER NOT NULL DEFAULT 0,
    filter     TEXT    NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
-- Serves ListTicketViews (a project's views a person sees) and the cascade when a project is deleted.
CREATE INDEX IF NOT EXISTS idx_ticket_views_project ON ticket_views(project_id, owner_id, id);
-- Serves the cascade when a user is deleted.
CREATE INDEX IF NOT EXISTS idx_ticket_views_owner ON ticket_views(owner_id);
