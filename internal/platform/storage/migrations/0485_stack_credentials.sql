-- A stack's own Nexul access, off until a person switches it on (ADR 0520): what its token may do in project_id, never
-- more than granted_by may; conversation_id is the one channel channels:post reaches. The row goes with the stack.
CREATE TABLE IF NOT EXISTS stack_credentials (
    stack_id        TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    project_id      TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    granted_by      TEXT    NOT NULL,
    rights          TEXT    NOT NULL DEFAULT '[]',
    conversation_id TEXT    NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    -- What its token wrote on writes_day, a day since 1970 in UTC, for its daily cap.
    writes_day      INTEGER NOT NULL DEFAULT 0,
    writes          INTEGER NOT NULL DEFAULT 0
);
-- Serves the project's cascade.
CREATE INDEX IF NOT EXISTS idx_stack_credentials_project ON stack_credentials(project_id);

-- The tokens handed to a stack's deploys: the serving one, and while a deploy runs the next one. An ended one is deleted.
CREATE TABLE IF NOT EXISTS stack_tokens (
    id           TEXT    PRIMARY KEY,
    stack_id     TEXT    NOT NULL REFERENCES stack_credentials(stack_id) ON DELETE CASCADE,
    deploy_id    TEXT    NOT NULL UNIQUE,
    token_hash   TEXT    NOT NULL UNIQUE,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);
-- Serves a stack's tokens, newest first, and the credential's cascade.
CREATE INDEX IF NOT EXISTS idx_stack_tokens_stack ON stack_tokens(stack_id, created_at, id);
