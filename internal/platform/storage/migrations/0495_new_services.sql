-- A service being started from a template repository: what its person answered and where each step is, so one that stops
-- half way carries on without making anything twice (ADR 0495). Only that person
-- sees it. An unfinished one goes when they dismiss it, a finished one when they start another in the project.
CREATE TABLE IF NOT EXISTS new_services (
    id         TEXT    PRIMARY KEY,
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    answers    TEXT    NOT NULL,
    steps      TEXT    NOT NULL,
    asked_at   INTEGER NOT NULL DEFAULT 0,
    finished   INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
-- Serves a person's unfinished ones in a project, newest first, dropping their finished ones, and the project's cascade.
CREATE INDEX IF NOT EXISTS idx_new_services_project_user ON new_services(project_id, user_id, finished, id);
-- Serves the person's cascade.
CREATE INDEX IF NOT EXISTS idx_new_services_user ON new_services(user_id);
