-- A stack's checks (ADR 0240): an HTTPS probe of one of its hostnames, or a heartbeat an outside job pings. One row per
-- check holds its state, its open episode and its newest 30 results as JSON, so a probe a minute never adds a row. Every
-- check starts switched off, and this migration creates none.
CREATE TABLE IF NOT EXISTS stack_checks (
    id               TEXT    PRIMARY KEY,
    stack_id         TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    kind             TEXT    NOT NULL CHECK (kind IN ('http', 'heartbeat')),
    name             TEXT    NOT NULL,
    hostname         TEXT    NOT NULL DEFAULT '',
    path             TEXT    NOT NULL DEFAULT '',
    -- token_hash is the SHA-256 of a heartbeat's ping token, which is shown once and never stored.
    token_hash       TEXT    NOT NULL DEFAULT '',
    interval_seconds INTEGER NOT NULL,
    grace_seconds    INTEGER NOT NULL DEFAULT 0,
    enabled          INTEGER NOT NULL DEFAULT 0,
    status           TEXT    NOT NULL DEFAULT 'pending',
    status_code      INTEGER NOT NULL DEFAULT 0,
    checked_at       INTEGER,
    next_run_at      INTEGER,
    fail_streak      INTEGER NOT NULL DEFAULT 0,
    ok_streak        INTEGER NOT NULL DEFAULT 0,
    -- failing_since is the open episode, NULL while there is none; episode_id names it in its events.
    failing_since    INTEGER,
    episode_id       TEXT    NOT NULL DEFAULT '',
    cert_expires_at  INTEGER,
    -- cert_warned is the last expiry warning sent, 21 or 7 days, 0 before one or after a renewal.
    cert_warned      INTEGER NOT NULL DEFAULT 0,
    history          TEXT    NOT NULL DEFAULT '[]',
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
);

-- Serves a stack's checks, oldest first, and the per-workspace count through stacks.
CREATE INDEX IF NOT EXISTS idx_stack_checks_stack ON stack_checks(stack_id, created_at, id);
-- Serves the scheduler's soonest due check and the due batch; only enabled checks are ever due.
CREATE INDEX IF NOT EXISTS idx_stack_checks_due ON stack_checks(next_run_at, id) WHERE enabled = 1;
-- Serves a heartbeat ping's lookup by its token's hash.
CREATE UNIQUE INDEX IF NOT EXISTS idx_stack_checks_token ON stack_checks(token_hash) WHERE token_hash <> '';
