-- What a scan of a stack's images found (ADR 0545). Scanning is off until someone who may change the instance's settings turns
-- it on, and this migration turns nothing on.
CREATE TABLE IF NOT EXISTS image_scan_settings (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    enabled    INTEGER NOT NULL,
    updated_by TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
);

-- One row per stack that was scanned or asked for: when it is next due and how its last scan ended.
CREATE TABLE IF NOT EXISTS stack_scans (
    stack_id      TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    due_at        INTEGER NOT NULL,
    -- scanned_at is the last scan that read an image, and ended_at the last one however it ended; NULL before the first.
    scanned_at    INTEGER,
    ended_at      INTEGER,
    error         TEXT    NOT NULL DEFAULT '',
    list_built_at INTEGER,
    list_note     TEXT    NOT NULL DEFAULT '',
    images        TEXT    NOT NULL DEFAULT '[]',
    left_out      INTEGER NOT NULL DEFAULT 0
);
-- Serves the loop's due scans and the soonest one after them.
CREATE INDEX IF NOT EXISTS idx_stack_scans_due ON stack_scans(due_at, stack_id);

-- One row per vulnerability of a package in an image of a stack. One a later scan no longer finds is gone, and kept 90 days, so
-- a rollback brings back what was accepted and tells nobody twice.
CREATE TABLE IF NOT EXISTS stack_findings (
    id              TEXT    PRIMARY KEY,
    stack_id        TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    image           TEXT    NOT NULL,
    vulnerability   TEXT    NOT NULL,
    package         TEXT    NOT NULL,
    kind            TEXT    NOT NULL DEFAULT '',
    installed       TEXT    NOT NULL DEFAULT '',
    fixed           TEXT    NOT NULL DEFAULT '',
    severity        TEXT    NOT NULL,
    -- place orders a stack's list: what can be fixed first, then the worst.
    place           INTEGER NOT NULL,
    url             TEXT    NOT NULL DEFAULT '',
    first_seen_at   INTEGER NOT NULL,
    last_seen_at    INTEGER NOT NULL,
    gone            INTEGER NOT NULL DEFAULT 0,
    -- told_at is when the stack's people were told of it, NULL for one they were not.
    told_at         INTEGER,
    accepted_at     INTEGER,
    accepted_by     TEXT    NOT NULL DEFAULT '',
    accepted_reason TEXT    NOT NULL DEFAULT '',
    -- Serves a scan finding its own rows again.
    UNIQUE (stack_id, image, vulnerability, package)
);
-- Serves a page of a stack's findings.
CREATE INDEX IF NOT EXISTS idx_stack_findings_list ON stack_findings(stack_id, gone, place, id);
