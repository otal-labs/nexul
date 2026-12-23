-- rewrites rows: every uploaded picture moves out of its person's row, which each request reads, to user_pictures (ADR 0581).
-- An empty one moves too: it says the person has none, where no row says they never chose. No other column changes.
CREATE TABLE IF NOT EXISTS user_pictures (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    picture TEXT NOT NULL
);
INSERT INTO user_pictures (user_id, picture)
SELECT id, avatar_override_url FROM users WHERE avatar_override_url IS NOT NULL;
ALTER TABLE users DROP COLUMN avatar_override_url;
