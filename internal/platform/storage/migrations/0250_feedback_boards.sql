-- A project's public feedback board (ADR 0287): site is its 128-bit random address while public and '' while off.
-- No board exists yet, so nothing to backfill.
CREATE TABLE IF NOT EXISTS feedback_boards (
    project_id TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    site       TEXT    NOT NULL DEFAULT '',
    title      TEXT    NOT NULL,
    updated_by TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
) WITHOUT ROWID;
CREATE UNIQUE INDEX IF NOT EXISTS idx_feedback_boards_site ON feedback_boards(site) WHERE site <> '';

-- A visitor's request; client is a keyed hash of the visitor's address, never the address. votes is counted in the
-- same write as each vote so a list sorts by it through the index. A deleted ticket sends its request back to open.
CREATE TABLE IF NOT EXISTS feedback_requests (
    id          TEXT    PRIMARY KEY,
    project_id  TEXT    NOT NULL REFERENCES feedback_boards(project_id) ON DELETE CASCADE,
    title       TEXT    NOT NULL,
    body        TEXT    NOT NULL,
    client      TEXT    NOT NULL,
    votes       INTEGER NOT NULL DEFAULT 0,
    ticket_id   TEXT    REFERENCES tickets(id) ON DELETE SET NULL,
    archived_at INTEGER,
    created_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_feedback_requests_board ON feedback_requests(project_id, votes DESC, created_at DESC);
-- Serve the per-client and per-board daily caps counted inside each post.
CREATE INDEX IF NOT EXISTS idx_feedback_requests_client ON feedback_requests(project_id, client, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_requests_ticket ON feedback_requests(ticket_id) WHERE ticket_id IS NOT NULL;

-- One vote per client per request; project_id is kept so a client's daily votes on a board count through one index.
CREATE TABLE IF NOT EXISTS feedback_votes (
    request_id TEXT    NOT NULL REFERENCES feedback_requests(id) ON DELETE CASCADE,
    project_id TEXT    NOT NULL,
    client     TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (request_id, client)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_feedback_votes_client ON feedback_votes(project_id, client, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_votes_board ON feedback_votes(project_id, created_at);

CREATE TABLE IF NOT EXISTS feedback_comments (
    id         TEXT    PRIMARY KEY,
    request_id TEXT    NOT NULL REFERENCES feedback_requests(id) ON DELETE CASCADE,
    project_id TEXT    NOT NULL,
    body       TEXT    NOT NULL,
    client     TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_feedback_comments_request ON feedback_comments(request_id, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_comments_client ON feedback_comments(project_id, client, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_comments_board ON feedback_comments(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_requests_day ON feedback_requests(project_id, created_at);
