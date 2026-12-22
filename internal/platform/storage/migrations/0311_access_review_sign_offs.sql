-- One row per access review an Owner signed off: who and when (ADR 0350). Never edited or deleted, and no foreign key,
-- so the record outlives the account.
CREATE TABLE IF NOT EXISTS access_review_sign_offs (
    id            TEXT    PRIMARY KEY,
    user_id       TEXT    NOT NULL,
    signed_off_at INTEGER NOT NULL
);
-- Serves ListAccessReviewSignOffs, newest first.
CREATE INDEX IF NOT EXISTS idx_access_review_sign_offs_at ON access_review_sign_offs(signed_off_at DESC, id DESC);

-- The monthly reminder to sign off. The row is the switch: there is none until an Owner turns it on, and turning it off
-- deletes it. sent_through is the start of the last month reminded of, so a restart reminds of none twice.
CREATE TABLE IF NOT EXISTS access_review_reminder (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    sent_through INTEGER NOT NULL
);
