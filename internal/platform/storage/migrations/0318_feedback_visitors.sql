-- Signing in to a feedback board with a mailed link, and mail when a request ships (ADR 0357). Both off on every board.
ALTER TABLE feedback_boards ADD COLUMN sign_in INTEGER NOT NULL DEFAULT 0;
ALTER TABLE feedback_boards ADD COLUMN ship_mail INTEGER NOT NULL DEFAULT 0;
-- When a request first shipped, whether or not anyone was mailed, so it is news once; NULL until then.
ALTER TABLE feedback_requests ADD COLUMN shipped_mail_at INTEGER;

-- A visitor who signed in: client is the keyed hash their votes and requests carry, address their email sealed with the
-- instance key. Gone when they ask, when the board stops taking sign-ins, or a year after they last signed in.
CREATE TABLE IF NOT EXISTS feedback_visitors (
    project_id TEXT    NOT NULL REFERENCES feedback_boards(project_id) ON DELETE CASCADE,
    client     TEXT    NOT NULL,
    address    TEXT    NOT NULL,
    seen_at    INTEGER NOT NULL,
    PRIMARY KEY (project_id, client)
) WITHOUT ROWID;
-- Serves the prune of visitors not seen for a year.
CREATE INDEX IF NOT EXISTS idx_feedback_visitors_seen ON feedback_visitors(seen_at);

-- An ask for a sign-in link, its link spent once, kept a day for the caps. asker and mailbox are keyed hashes, never an
-- address; mailbox is empty for an ask past that mailbox's own cap, which mailed nothing.
CREATE TABLE IF NOT EXISTS feedback_sign_ins (
    id         TEXT    PRIMARY KEY,
    project_id TEXT    NOT NULL REFERENCES feedback_boards(project_id) ON DELETE CASCADE,
    asker      TEXT    NOT NULL,
    mailbox    TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    used_at    INTEGER
) WITHOUT ROWID;
-- Serves the daily caps counted inside each ask, and the prune.
CREATE INDEX IF NOT EXISTS idx_feedback_sign_ins_day ON feedback_sign_ins(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_sign_ins_age ON feedback_sign_ins(created_at);

-- One mail still to send about a shipped request; it goes with the visitor's address.
CREATE TABLE IF NOT EXISTS feedback_ship_mails (
    request_id TEXT    NOT NULL REFERENCES feedback_requests(id) ON DELETE CASCADE,
    project_id TEXT    NOT NULL,
    client     TEXT    NOT NULL,
    tries      INTEGER NOT NULL DEFAULT 0,
    next_at    INTEGER NOT NULL,
    PRIMARY KEY (request_id, client),
    FOREIGN KEY (project_id, client) REFERENCES feedback_visitors(project_id, client) ON DELETE CASCADE
) WITHOUT ROWID;
-- Serves the sender, which reads what is due first, and the cascade from a visitor.
CREATE INDEX IF NOT EXISTS idx_feedback_ship_mails_due ON feedback_ship_mails(next_at);
CREATE INDEX IF NOT EXISTS idx_feedback_ship_mails_visitor ON feedback_ship_mails(project_id, client);
