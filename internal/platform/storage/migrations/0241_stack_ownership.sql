-- A stack's ownership (ADR 0276): who its new crash and error tickets go to. People are stored by user id, so a login
-- change keeps them. No stack has one yet, so nothing to backfill and every stack files tickets as before.
CREATE TABLE IF NOT EXISTS stack_ownership (
    stack_id   TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    owner_id   TEXT    NOT NULL DEFAULT '',
    rules      TEXT    NOT NULL DEFAULT '[]',
    codeowners INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL
) WITHOUT ROWID;

-- Serves CODEOWNERS mapping, which looks up GitHub accounts by login without case.
CREATE INDEX IF NOT EXISTS idx_user_identities_provider_login_nocase ON user_identities(provider, lower(login));
