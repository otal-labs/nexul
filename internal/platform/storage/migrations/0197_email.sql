-- Mail leaves only while the instance's switch is on (ADR 0224); the SMTP server itself stays the email connector's credential.
CREATE TABLE IF NOT EXISTS email_settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    enabled     INTEGER NOT NULL DEFAULT 0,
    updated_by  TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL,
    -- The last refused or unreachable send, until the next one succeeds, so a broken server shows on Settings.
    last_error     TEXT    NOT NULL DEFAULT '',
    last_error_at  INTEGER NOT NULL DEFAULT 0
);

-- Booking pages already mail through a configured connector; the switch starts on for them so their invites keep going.
INSERT OR IGNORE INTO email_settings (id, enabled, updated_by, updated_at)
SELECT 1, 1, '', CAST(strftime('%s', 'now') AS INTEGER) FROM connector_credentials WHERE connector_id = 'email';

-- A person's missed-item mail: where it goes, how much, and the newest inbox item already mailed. mailed_through starts
-- at the moment it is turned on, so the inbox from before is never mailed. The token is the unsubscribe link's secret.
CREATE TABLE IF NOT EXISTS email_preferences (
    user_id            TEXT    PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    address            TEXT    NOT NULL,
    level              TEXT    NOT NULL DEFAULT 'off' CHECK (level IN ('off', 'mentions', 'all')),
    mailed_through     INTEGER NOT NULL,
    unsubscribe_token  TEXT    NOT NULL,
    updated_at         INTEGER NOT NULL
);
-- EmailPreferenceByToken: the unsubscribe link finds its row.
CREATE UNIQUE INDEX IF NOT EXISTS idx_email_preferences_token ON email_preferences(unsubscribe_token);

-- Addresses whose owner pressed unsubscribe: no one can set them or mail missed items to them again, since nobody
-- confirms an address before it is used.
CREATE TABLE IF NOT EXISTS email_unsubscribed (
    address  TEXT    PRIMARY KEY COLLATE NOCASE,
    at       INTEGER NOT NULL
);

-- How many times each invitation's link was mailed, capped so one link cannot be sent to any number of addresses.
CREATE TABLE IF NOT EXISTS invitation_mails (
    invitation_id  TEXT    PRIMARY KEY REFERENCES invitations(id) ON DELETE CASCADE,
    sent           INTEGER NOT NULL
);
