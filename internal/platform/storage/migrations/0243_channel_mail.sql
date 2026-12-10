-- A bot of kind email posts the mail sent to its address into its conversation (ADR 0278); a webhook bot has none.
ALTER TABLE botwebhooks ADD COLUMN kind TEXT NOT NULL DEFAULT 'webhook';
-- The address's secret part, kept as a project's address keeps its own (ADR 0243); empty while the bot is deleted.
ALTER TABLE botwebhooks ADD COLUMN mail_token TEXT NOT NULL DEFAULT '';
-- GetBotwebhookByMailToken: the relay names the bot by its address alone.
CREATE UNIQUE INDEX IF NOT EXISTS idx_botwebhooks_mail_token ON botwebhooks(mail_token) WHERE mail_token <> '';
-- The senders the address takes, one address or @domain per line; empty takes anyone who has the address.
ALTER TABLE botwebhooks ADD COLUMN mail_senders TEXT NOT NULL DEFAULT '';
-- Mail the address dropped, counted per hour from the first drop, for the channel's bot managers to see.
ALTER TABLE botwebhooks ADD COLUMN mail_drop_window INTEGER NOT NULL DEFAULT 0;
ALTER TABLE botwebhooks ADD COLUMN mail_dropped INTEGER NOT NULL DEFAULT 0;
-- Mailed files left out past the size caps, counted the same way.
ALTER TABLE botwebhooks ADD COLUMN mail_files_window INTEGER NOT NULL DEFAULT 0;
ALTER TABLE botwebhooks ADD COLUMN mail_files_left INTEGER NOT NULL DEFAULT 0;

-- Every mail posted into a channel, by Message-ID and address, so a mail posts once in each channel however often it
-- arrives; its caps count from here, apart from ticket mail's, so a flood to a channel never holds a project's mail back.
CREATE TABLE IF NOT EXISTS email_channel_inbound (
    message_id   TEXT    NOT NULL,
    bot_id       TEXT    NOT NULL REFERENCES botwebhooks(id) ON DELETE CASCADE,
    sender       TEXT    NOT NULL COLLATE NOCASE,
    posted_id    TEXT    NOT NULL DEFAULT '',
    received_at  INTEGER NOT NULL,
    PRIMARY KEY (message_id, bot_id)
);
-- CountEmailChannelRecent: the sender, channel and total caps, read in one pass over the last hour's mail.
CREATE INDEX IF NOT EXISTS idx_email_channel_inbound_received ON email_channel_inbound(received_at);
