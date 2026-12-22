-- A branch copy whose rule asks for a sign-in before its hostnames answer (ADR 0422). It is the copy's own, so removing the
-- rule never opens a copy that still runs. Off for every stack that exists.
ALTER TABLE stacks ADD COLUMN require_login INTEGER NOT NULL DEFAULT 0;

-- One browser's way into one hostname of such a copy, by the hash of the cookie it holds there. It ends with the Nexul session
-- it came from, whose row takes it along.
CREATE TABLE IF NOT EXISTS preview_sessions (
    token_hash TEXT    PRIMARY KEY,
    session_id TEXT    NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    stack_id   TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    host       TEXT    NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_preview_sessions_session ON preview_sessions(session_id);
CREATE INDEX IF NOT EXISTS idx_preview_sessions_user ON preview_sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_preview_sessions_stack ON preview_sessions(stack_id);
CREATE INDEX IF NOT EXISTS idx_preview_sessions_expires ON preview_sessions(expires_at);
