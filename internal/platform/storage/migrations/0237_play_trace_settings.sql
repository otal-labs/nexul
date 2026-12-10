-- Whether finished play runs are sent to the log store as traces, one row; off until an owner turns it on (ADR 0272).
CREATE TABLE IF NOT EXISTS play_trace_settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    enabled     INTEGER NOT NULL DEFAULT 0,
    updated_by  TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL
);
