-- What merging a duplicate did to its GitHub issue, so it is commented on and closed once, and opened again on un-merge
-- only when Nexul closed it (ADR 0578). due_at and the tried times are unix milliseconds; due_at is null while nothing
-- waits. closed_at is GitHub's own time, in seconds.
CREATE TABLE IF NOT EXISTS github_issue_merges (
    ticket_id        TEXT PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    step             TEXT NOT NULL CHECK (step IN ('closing', 'closed', 'opening', 'left')),
    due_at           INTEGER,
    attempts         INTEGER NOT NULL DEFAULT 0,
    comment_id       INTEGER NOT NULL DEFAULT 0,
    comment_tried_at INTEGER,
    close_tried_at   INTEGER,
    closed_at        INTEGER
);
-- Serves DueIssueMerges and NextIssueMergeDue.
CREATE INDEX IF NOT EXISTS idx_github_issue_merges_due ON github_issue_merges(due_at, ticket_id) WHERE due_at IS NOT NULL;
