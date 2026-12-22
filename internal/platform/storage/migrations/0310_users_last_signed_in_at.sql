-- rewrites rows: none when it runs; the trigger below writes one person's time as a session of theirs ends.
-- When a person was last signed in, kept once their sessions are gone (ADR 0282). NULL until the first session of theirs
-- to end after this ran: nothing older is known.
ALTER TABLE users ADD COLUMN last_signed_in_at INTEGER;

-- A trigger, so every way a session ends (sign out, expiry, single sign-on, a removed account) keeps its last activity.
CREATE TRIGGER IF NOT EXISTS sessions_last_signed_in_ad AFTER DELETE ON sessions BEGIN
    UPDATE users SET last_signed_in_at = MAX(COALESCE(last_signed_in_at, 0), old.last_active_at) WHERE id = old.user_id;
END;
