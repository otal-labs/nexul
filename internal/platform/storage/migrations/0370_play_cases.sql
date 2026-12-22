-- A saved run of a ticket play, to try the play's texts on again (ADR 0410). It keeps its own copy of the ticket, so
-- ticket_id and trail_id name rows that may be gone.
CREATE TABLE play_cases (
    id                  TEXT PRIMARY KEY,
    play_id             TEXT NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    project_id          TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    ticket_id           TEXT NOT NULL,
    trail_id            TEXT NOT NULL,
    ticket_key          TEXT NOT NULL,
    title               TEXT NOT NULL,
    body                TEXT NOT NULL,
    stranger            INTEGER NOT NULL DEFAULT 0,
    -- What the saved run was told beside the play's text, and who told it: never the person who runs the case.
    custom_instructions TEXT NOT NULL DEFAULT '',
    told_by             TEXT NOT NULL DEFAULT '',
    inputs              TEXT NOT NULL DEFAULT '{}',
    check_command       TEXT NOT NULL,
    base_commit         TEXT NOT NULL DEFAULT '',
    created_by          TEXT NOT NULL,
    created_at          INTEGER NOT NULL,
    archived_at         INTEGER
);
CREATE INDEX idx_play_cases_play ON play_cases(play_id, created_at);
CREATE INDEX idx_play_cases_project ON play_cases(project_id);
CREATE INDEX idx_play_cases_archived ON play_cases(archived_at) WHERE archived_at IS NOT NULL;

-- One agent run of a case with one version of the play's instructions, and how its check ended.
CREATE TABLE play_case_runs (
    id         TEXT PRIMARY KEY,
    case_id    TEXT NOT NULL REFERENCES play_cases(id) ON DELETE CASCADE,
    version    INTEGER NOT NULL,
    person_id  TEXT NOT NULL,
    computer   TEXT NOT NULL,
    -- The commit the run started from, read as it was pressed.
    started_from TEXT NOT NULL DEFAULT '',
    model      TEXT NOT NULL,
    state      TEXT NOT NULL,
    exit_code  INTEGER,
    error      TEXT NOT NULL DEFAULT '',
    output     TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    started_at INTEGER,
    ended_at   INTEGER
);
CREATE INDEX idx_play_case_runs_case ON play_case_runs(case_id, created_at);
CREATE INDEX idx_play_case_runs_open ON play_case_runs(state) WHERE state IN ('queued', 'running', 'checking', 'stopping');

-- An agent that may be going for a case's run, from before its prompt goes out until it is known to be over. It names no
-- other table's row, so deleting the case, its play or its project leaves what it takes to stop the agent.
CREATE TABLE play_case_turns (
    run_id      TEXT PRIMARY KEY,
    case_id     TEXT NOT NULL,
    person_id   TEXT NOT NULL,
    computer_id TEXT NOT NULL,
    session_id  TEXT NOT NULL,
    turn_id     TEXT NOT NULL,
    opened_at   INTEGER NOT NULL
);
