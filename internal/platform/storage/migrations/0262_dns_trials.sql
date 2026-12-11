-- A gateway or exposure created on trial (ADR 0299): it is removed at deadline unless a person confirms it first.
CREATE TABLE IF NOT EXISTS dns_trials (
    id          TEXT    PRIMARY KEY,
    gateway_id  TEXT    NOT NULL DEFAULT '',
    exposure_id TEXT    NOT NULL DEFAULT '',
    label       TEXT    NOT NULL DEFAULT '',
    actor_id    TEXT    NOT NULL DEFAULT '',
    -- reverting is the revert's claim: taken before anything is deleted, so a confirm can no longer win after it.
    -- failed is a revert the provider refused until the server stopped trying; its audit row says what is left.
    state       TEXT    NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'reverting', 'confirmed', 'reverted', 'failed')),
    -- keep_record is set when the exposure adopted a DNS record that existed before it, which a revert never deletes.
    keep_record INTEGER NOT NULL DEFAULT 0,
    -- keep_stack is set when the gateway's backing stack existed before it, which a revert never deletes.
    keep_stack  INTEGER NOT NULL DEFAULT 0,
    -- prev_route is the tunnel route the hostname had before the exposure; a revert puts it back.
    prev_route  TEXT    NOT NULL DEFAULT '',
    -- removed lists what the revert has deleted so far, written with each delete so a restart still knows.
    removed     TEXT    NOT NULL DEFAULT '',
    deadline    INTEGER NOT NULL,
    settled_by  TEXT    NOT NULL DEFAULT '',
    settled_at  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL
);

-- The revert loop reads only pending trials, soonest deadline first.
CREATE INDEX IF NOT EXISTS idx_dns_trials_pending ON dns_trials(deadline) WHERE state = 'pending';

-- Whether creates go on trial at all, and for how long; no row means off, as on every instance before ADR 0299.
CREATE TABLE IF NOT EXISTS dns_trial_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    enabled        INTEGER NOT NULL DEFAULT 0,
    window_seconds INTEGER NOT NULL DEFAULT 60,
    updated_by     TEXT    NOT NULL DEFAULT '',
    updated_at     INTEGER NOT NULL
);
