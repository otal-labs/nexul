-- Whether an outbound post a person aims (an integration's webhook, a notification destination) may reach a private
-- network or this host, one row (ADR 0306). Off on a fresh install; on where an integration already posts to a
-- webhook, since that relay reached any address before and an Owner's receiver on their own network must keep working.
CREATE TABLE IF NOT EXISTS private_network_settings (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    enabled     INTEGER NOT NULL DEFAULT 0,
    updated_by  TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL
);

INSERT INTO private_network_settings (id, enabled, updated_by, updated_at)
SELECT 1, EXISTS (SELECT 1 FROM integration_installs WHERE revoked_at IS NULL AND webhook_url != ''), '', CAST(strftime('%s', 'now') AS INTEGER)
WHERE NOT EXISTS (SELECT 1 FROM private_network_settings);

-- Why a delivery failed or was refused, for the Owner reading the integration's deliveries.
ALTER TABLE integration_deliveries ADD COLUMN last_error TEXT NOT NULL DEFAULT '';
