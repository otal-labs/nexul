-- A person's approval to run a split goal's pieces: with which play and how many at once (ADR 0344).
CREATE TABLE goal_runs (
    goal_id      TEXT PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    play_id      TEXT NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    max_parallel INTEGER NOT NULL,
    approved_by  TEXT NOT NULL,
    approved_at  INTEGER NOT NULL
);
CREATE INDEX idx_goal_runs_play ON goal_runs(play_id);

-- Who agreed to run one piece, with which play, on their own computer. item_id is the queued run the agreement was spent
-- on, so it starts one run; withdrawn holds a standing opt-in off the piece.
CREATE TABLE goal_run_pieces (
    ticket_id TEXT PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    goal_id   TEXT NOT NULL REFERENCES goal_runs(goal_id) ON DELETE CASCADE,
    play_id   TEXT NOT NULL,
    person_id TEXT NOT NULL,
    standing  INTEGER NOT NULL DEFAULT 0,
    withdrawn INTEGER NOT NULL DEFAULT 0,
    item_id   TEXT NOT NULL DEFAULT '',
    agreed_at INTEGER NOT NULL
);
CREATE INDEX idx_goal_run_pieces_goal ON goal_run_pieces(goal_id);

-- A person's standing yes to running one play on the pieces they are the developer of; no row, the default, is no.
CREATE TABLE goal_run_opt_ins (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    play_id    TEXT NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, play_id)
);
CREATE INDEX idx_goal_run_opt_ins_play ON goal_run_opt_ins(play_id);

-- The goal a queued run is a piece of; empty for every other run, and for every run queued before this.
ALTER TABLE play_queue ADD COLUMN goal_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_play_queue_goal ON play_queue(goal_id) WHERE goal_id != '';
