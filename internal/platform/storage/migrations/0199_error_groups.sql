-- Error tracking (ADR 0226): a stack's Sentry-protocol DSN, and the groups its events fold into. The integer id is the
-- DSN's project number, which every Sentry SDK requires to be numeric; deleting the row turns tracking off.
CREATE TABLE IF NOT EXISTS error_dsns (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    stack_id   TEXT    NOT NULL UNIQUE REFERENCES stacks(id) ON DELETE CASCADE,
    public_key TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);

-- One row per fingerprint per stack. latest is the newest event's kept fields as JSON; noted_at is when its ticket's
-- count note and live frame last went out, so a burst writes them once a minute. A ticket deleted leaves the group.
CREATE TABLE IF NOT EXISTS error_groups (
    id          TEXT    PRIMARY KEY,
    stack_id    TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    fingerprint TEXT    NOT NULL,
    title       TEXT    NOT NULL,
    culprit     TEXT    NOT NULL DEFAULT '',
    level       TEXT    NOT NULL DEFAULT 'error',
    status      TEXT    NOT NULL DEFAULT 'open',
    event_count INTEGER NOT NULL DEFAULT 1,
    first_seen  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL,
    ticket_id   TEXT    REFERENCES tickets(id) ON DELETE SET NULL,
    latest      TEXT    NOT NULL DEFAULT '{}',
    noted_at    INTEGER NOT NULL,
    UNIQUE (stack_id, fingerprint)
);
-- Serves ListErrorGroups (a stack's groups, newest first) and CountLiveErrorGroups (the per-stack cap).
CREATE INDEX IF NOT EXISTS idx_error_groups_stack_seen ON error_groups(stack_id, last_seen DESC, id);
-- Serves DeleteErrorGroupsBefore, the daily retention sweep across every stack.
CREATE INDEX IF NOT EXISTS idx_error_groups_seen ON error_groups(last_seen);
