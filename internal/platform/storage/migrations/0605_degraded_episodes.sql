-- A stretch of a container that runs while its healthcheck fails, opened once it has been unhealthy for two minutes (ADR 0601).
-- output is the start of what the healthcheck last printed, with the stack's values hidden; ended_by is healthy, stopped, crashed
-- or replaced. A new table, so nothing of an older release is touched.
CREATE TABLE degraded_episodes (
    id                   TEXT PRIMARY KEY,
    stack_id             TEXT NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    service              TEXT NOT NULL,
    container            TEXT NOT NULL,
    started_at           INTEGER NOT NULL,
    output               TEXT NOT NULL DEFAULT '',
    ended_at             INTEGER,
    ended_by             TEXT NOT NULL DEFAULT '',
    retrospective_doc_id TEXT NOT NULL DEFAULT ''
);
-- Serves the open episodes, and refuses a second open one for a container.
CREATE UNIQUE INDEX idx_degraded_episodes_open ON degraded_episodes(stack_id, container) WHERE ended_at IS NULL;
-- Serves a status page's stretches.
CREATE INDEX idx_degraded_episodes_ended ON degraded_episodes(stack_id, ended_at);
CREATE INDEX idx_degraded_episodes_retrospective ON degraded_episodes(retrospective_doc_id) WHERE retrospective_doc_id != '';
