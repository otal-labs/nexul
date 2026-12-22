-- A project's visual checks (ADR 0430): pictures testers hand over on tickets, held beside the baselines people approve.
-- A page taken off the list keeps its row, with its baselines, for 30 days so putting it back loses nothing.
CREATE TABLE IF NOT EXISTS visual_pages (
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    path       TEXT    NOT NULL,
    position   INTEGER NOT NULL,
    removed_at INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (project_id, path)
);

-- Pictures are their own table, never attachments, so what drops the old ones can reach no file anyone uploaded.
CREATE TABLE IF NOT EXISTS visual_pictures (
    id         TEXT    PRIMARY KEY,
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    pixels     TEXT    NOT NULL,
    width      INTEGER NOT NULL,
    height     INTEGER NOT NULL,
    size       INTEGER NOT NULL,
    data       BLOB    NOT NULL,
    created_at INTEGER NOT NULL
);
-- Two pictures with the same pixels are one row, found by their hash; also serves the cascade from a project.
CREATE UNIQUE INDEX IF NOT EXISTS idx_visual_pictures_pixels ON visual_pictures(project_id, pixels);

-- The newest picture of each page and width a ticket has.
CREATE TABLE IF NOT EXISTS visual_shots (
    ticket_id      TEXT    NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    project_id     TEXT    NOT NULL,
    path           TEXT    NOT NULL,
    width          INTEGER NOT NULL,
    picture_id     TEXT    NOT NULL REFERENCES visual_pictures(id),
    compared_to    TEXT    NOT NULL DEFAULT '',
    changed_pixels INTEGER NOT NULL DEFAULT 0,
    deploy_id      TEXT    NOT NULL DEFAULT '',
    deploy_commit  TEXT    NOT NULL DEFAULT '',
    author         TEXT    NOT NULL,
    by_agent       INTEGER NOT NULL DEFAULT 0,
    created_at     INTEGER NOT NULL,
    PRIMARY KEY (ticket_id, project_id, path, width),
    FOREIGN KEY (project_id, path) REFERENCES visual_pages(project_id, path) ON DELETE CASCADE
);
-- Serves the cascade from a page, and dropping a project's oldest shots past what it may hold.
CREATE INDEX IF NOT EXISTS idx_visual_shots_page ON visual_shots(project_id, path);
-- Serves the check that a picture is still shown.
CREATE INDEX IF NOT EXISTS idx_visual_shots_picture ON visual_shots(picture_id);
-- Serves dropping shots by age.
CREATE INDEX IF NOT EXISTS idx_visual_shots_created ON visual_shots(created_at);

-- Every picture a person approved for a page and width, newest first the baseline; ticket_id outlives its ticket.
CREATE TABLE IF NOT EXISTS visual_baselines (
    id          TEXT    PRIMARY KEY,
    project_id  TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    width       INTEGER NOT NULL,
    picture_id  TEXT    NOT NULL REFERENCES visual_pictures(id),
    ticket_id   TEXT    NOT NULL,
    approved_by TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    FOREIGN KEY (project_id, path) REFERENCES visual_pages(project_id, path) ON DELETE CASCADE
);
-- Serves the current baseline of a page and width, and the cascade from a page. Ids sort by time.
CREATE INDEX IF NOT EXISTS idx_visual_baselines_page ON visual_baselines(project_id, path, width, id);
-- Serves the check that a picture is still a baseline.
CREATE INDEX IF NOT EXISTS idx_visual_baselines_picture ON visual_baselines(picture_id);
