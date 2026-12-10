-- Who gets a weekly what-shipped notice in their inbox, and the end of the last week filed for them (ADR 0247). A row is
-- the switch: nobody has one until they turn it on, and turning it off deletes it. The items are never copied here.
CREATE TABLE IF NOT EXISTS shipped_digests (
    user_id      TEXT    PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    sent_through INTEGER NOT NULL
);
