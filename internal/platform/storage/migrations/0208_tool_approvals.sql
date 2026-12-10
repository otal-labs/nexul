-- A token's ask-first tools and the approvals its calls to them wait on (ADR 0236); every existing token asks nothing.
ALTER TABLE personal_access_tokens ADD COLUMN ask_tools TEXT NOT NULL DEFAULT '[]';

CREATE TABLE IF NOT EXISTS tool_approvals (
    id             TEXT    PRIMARY KEY,
    token_id       TEXT    NOT NULL REFERENCES personal_access_tokens(id) ON DELETE CASCADE,
    user_id        TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tool           TEXT    NOT NULL,
    arguments      TEXT    NOT NULL,
    arguments_hash TEXT    NOT NULL,
    status         TEXT    NOT NULL CHECK (status IN ('pending', 'approved', 'denied', 'used', 'expired')),
    reason         TEXT    NOT NULL DEFAULT '',
    decided_by     TEXT    NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER NOT NULL,
    decided_at     INTEGER,
    used_at        INTEGER
);
-- One open ask per exact call, so a retried call waits on the same approval instead of asking again.
CREATE UNIQUE INDEX IF NOT EXISTS idx_tool_approvals_pending ON tool_approvals(token_id, tool, arguments_hash) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_tool_approvals_user ON tool_approvals(user_id, created_at DESC);

-- An event a gated token's call wrote carries its ask-first tools, and so does the auto run it queues and the run's trail,
-- so the run is held to them too; every existing row is held to nothing.
ALTER TABLE outbox ADD COLUMN held_to TEXT NOT NULL DEFAULT '';
ALTER TABLE play_queue ADD COLUMN held_to TEXT NOT NULL DEFAULT '';
ALTER TABLE play_trails ADD COLUMN held_to TEXT NOT NULL DEFAULT '';
