-- Mail comes in only while this switch is on, from a relay that signs each mail with the sealed secret (ADR 0243).
ALTER TABLE email_settings ADD COLUMN inbound_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE email_settings ADD COLUMN inbound_address TEXT NOT NULL DEFAULT '';
ALTER TABLE email_settings ADD COLUMN inbound_secret TEXT NOT NULL DEFAULT '';

-- A project files mail only once someone turns its address on; the token is the address's secret part.
CREATE TABLE IF NOT EXISTS email_project_addresses (
    project_id  TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    token       TEXT    NOT NULL UNIQUE,
    created_by  TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL
);

-- Every mail that filed a ticket, by Message-ID, so a mail files once however often it arrives, and the hourly caps
-- count from here. A claim left without a ticket for minutes is a crash between the two writes and is taken again.
CREATE TABLE IF NOT EXISTS email_inbound (
    message_id   TEXT    PRIMARY KEY,
    project_id   TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sender       TEXT    NOT NULL COLLATE NOCASE,
    ticket_id    TEXT    NOT NULL DEFAULT '',
    received_at  INTEGER NOT NULL
);
-- CountEmailInboundRecent: the sender, project and instance caps, read in one pass over the last hour's mail.
CREATE INDEX IF NOT EXISTS idx_email_inbound_received ON email_inbound(received_at);

-- Mail a project's address dropped past a cap, counted per hour from the first drop, which alone tells its managers.
CREATE TABLE IF NOT EXISTS email_inbound_drops (
    project_id    TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    window_start  INTEGER NOT NULL,
    dropped       INTEGER NOT NULL
);
