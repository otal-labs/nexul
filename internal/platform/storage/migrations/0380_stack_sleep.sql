-- When a branch copy's hostnames last saw a request and whether it is asleep (ADR 0420). A row exists only for a copy whose
-- branch rule lets it sleep, or that slept; this migration creates none.
CREATE TABLE IF NOT EXISTS stack_sleep (
    stack_id        TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    last_request_at INTEGER NOT NULL,
    -- asleep_at is when its containers were stopped, NULL while it is awake.
    asleep_at       INTEGER,
    -- waking_at is when it was last asked to start, and wake_error why that did not work.
    waking_at       INTEGER,
    wake_error      TEXT    NOT NULL DEFAULT ''
);
