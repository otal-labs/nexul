-- A week of a project's on-call rotation that one person asked another to take, or that another has taken (ADR 0579).
-- One row a week: holder_id has the week instead of the usual turn once they accepted, for_id is who gave it away, and
-- offered_by is who asked offered_to and still waits for an answer until offer_ends_at. A row goes once its week is over,
-- and all of a project's go with its rotation.
CREATE TABLE IF NOT EXISTS on_call_handovers (
    project_id    TEXT    NOT NULL REFERENCES on_call_rotations(project_id) ON DELETE CASCADE,
    week          INTEGER NOT NULL,
    holder_id     TEXT    NOT NULL DEFAULT '',
    for_id        TEXT    NOT NULL DEFAULT '',
    offered_by    TEXT    NOT NULL DEFAULT '',
    offered_to    TEXT    NOT NULL DEFAULT '',
    offer_ends_at INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, week)
) WITHOUT ROWID;
