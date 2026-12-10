-- Replies to notification mail post as comments only once someone turns them on (ADR 0263).
ALTER TABLE email_settings ADD COLUMN replies_enabled INTEGER NOT NULL DEFAULT 0;

-- One reply address per mail: the token is kept only as its hash, for one person and one ticket, until it expires.
CREATE TABLE IF NOT EXISTS email_reply_tokens (
    token_hash  TEXT    PRIMARY KEY,
    user_id     TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    ticket_id   TEXT    NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    address     TEXT    NOT NULL COLLATE NOCASE,
    expires_at  INTEGER NOT NULL
);
-- DeleteExpiredEmailReplyTokens: each mint clears what has expired.
CREATE INDEX IF NOT EXISTS idx_email_reply_tokens_expires ON email_reply_tokens(expires_at);

-- Revoking deletes, in the write that revokes, whichever path makes it: replies or inbound mail turned off ends every
-- reply address, and a person's changed or stopped mail, or their account no longer active, ends theirs.
CREATE TRIGGER IF NOT EXISTS email_reply_tokens_settings_au AFTER UPDATE OF replies_enabled, inbound_enabled ON email_settings
WHEN new.replies_enabled = 0 OR new.inbound_enabled = 0 BEGIN
    DELETE FROM email_reply_tokens;
END;
CREATE TRIGGER IF NOT EXISTS email_reply_tokens_preferences_au AFTER UPDATE OF address, level ON email_preferences
WHEN old.address IS NOT new.address OR old.level IS NOT new.level BEGIN
    DELETE FROM email_reply_tokens WHERE user_id = new.user_id;
END;
CREATE TRIGGER IF NOT EXISTS email_reply_tokens_users_au AFTER UPDATE OF account_status ON users
WHEN new.account_status <> 'active' BEGIN
    DELETE FROM email_reply_tokens WHERE user_id = new.id;
END;
