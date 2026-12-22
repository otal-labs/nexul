-- A project's own ticket fields (ADR 0380). A removed field keeps its row and its values, hidden until it is restored.
CREATE TABLE IF NOT EXISTS ticket_fields (
    id         TEXT    PRIMARY KEY,
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    kind       TEXT    NOT NULL CHECK (kind IN ('text', 'choice', 'date')),
    options    TEXT    NOT NULL DEFAULT '[]',
    removed    INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);
-- Serves a project's fields in order and the cascade when a project is deleted.
CREATE INDEX IF NOT EXISTS idx_ticket_fields_project ON ticket_fields(project_id, created_at, id);
-- Two shown fields never share a name, so an agent can set one by name.
CREATE UNIQUE INDEX IF NOT EXISTS idx_ticket_fields_name ON ticket_fields(project_id, name COLLATE NOCASE) WHERE removed = 0;

-- One value per ticket and field; an empty value has no row.
CREATE TABLE IF NOT EXISTS ticket_field_values (
    ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    field_id  TEXT NOT NULL REFERENCES ticket_fields(id) ON DELETE CASCADE,
    value     TEXT NOT NULL,
    PRIMARY KEY (ticket_id, field_id)
);
-- Serves the cascade when a field goes with its project.
CREATE INDEX IF NOT EXISTS idx_ticket_field_values_field ON ticket_field_values(field_id);
