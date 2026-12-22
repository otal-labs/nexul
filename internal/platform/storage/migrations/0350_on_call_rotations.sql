-- A project's on-call rotation (ADR 0390): the workspace role whose holders take a week each. No project has one until a
-- person sets it. since is when it was turned on, so an outage already open then pages nobody.
CREATE TABLE IF NOT EXISTS on_call_rotations (
    project_id TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    role_id    TEXT    NOT NULL,
    set_by     TEXT    NOT NULL,
    since      INTEGER NOT NULL
) WITHOUT ROWID;

-- The pages an outage sent: how many, when the last one went and to whom.
ALTER TABLE service_outages ADD COLUMN page_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_outages ADD COLUMN paged_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_outages ADD COLUMN paged_user_id TEXT NOT NULL DEFAULT '';
