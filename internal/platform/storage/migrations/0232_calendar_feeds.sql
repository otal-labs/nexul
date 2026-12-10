-- A person's calendar feed (ADR 0264): the hash of the secret its address carries, never the secret. A row is the
-- switch: nobody has one until they make it, rotating replaces the hash, and turning it off deletes the row. The
-- UNIQUE index serves CalendarFeedOwner, the anonymous fetch's lookup by hash.
CREATE TABLE IF NOT EXISTS calendar_feeds (
    user_id     TEXT    PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret_hash TEXT    NOT NULL UNIQUE,
    created_at  INTEGER NOT NULL
);
