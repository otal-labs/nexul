-- Deliveries of connected git hosts whose host has yet to be asked about them (ADR 0525), in the order they came. host is
-- the key its repositories' owners carry, repo_id the repository's id there, and the delivery itself is the event in outbox.
-- A row goes once its host has answered or it was given up on. next_attempt_at is in milliseconds.
CREATE TABLE IF NOT EXISTS git_host_deliveries (
    seq             INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id        TEXT    NOT NULL UNIQUE,
    host            TEXT    NOT NULL,
    repo_id         INTEGER NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL
);
-- Serves ListGitHostDeliveries, which looks for an earlier delivery of the same repository.
CREATE INDEX IF NOT EXISTS idx_git_host_deliveries_repo ON git_host_deliveries(host, repo_id, seq);
