-- Notification destinations (ADR 0227): where a workspace's chosen events post outside Nexul, a Slack or Discord
-- incoming webhook or a signed webhook, and the queue of their sends. url and secret are sealed with the instance key;
-- events is a JSON array of event names; an empty project_id takes every project; failures counts the sends given up
-- in a row, which switch it off at three.
CREATE TABLE IF NOT EXISTS notification_destinations (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL,
    url          TEXT NOT NULL,
    secret       TEXT NOT NULL DEFAULT '',
    events       TEXT NOT NULL DEFAULT '[]',
    project_id   TEXT NOT NULL DEFAULT '',
    enabled      INTEGER NOT NULL DEFAULT 1,
    owner_id     TEXT NOT NULL,
    failures     INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);
-- A workspace's destinations in the order they were added: the settings list and each event's fan-out.
CREATE INDEX IF NOT EXISTS idx_notification_destinations_workspace ON notification_destinations(workspace_id, created_at, id);

-- One row per destination and event, the queue the relay sends from and the receipt a repeated event finds: status is
-- pending, sent, failed (given up) or skipped (its owner could not read it, or it was switched off). Finished rows go
-- after 30 days.
CREATE TABLE IF NOT EXISTS notification_deliveries (
    id              TEXT PRIMARY KEY,
    destination_id  TEXT NOT NULL REFERENCES notification_destinations(id) ON DELETE CASCADE,
    event_key       TEXT NOT NULL,
    event           TEXT NOT NULL,
    title           TEXT NOT NULL,
    link            TEXT NOT NULL DEFAULT '',
    subject_type    TEXT NOT NULL DEFAULT '',
    subject_id      TEXT NOT NULL DEFAULT '',
    project_id      TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL,
    http_status     INTEGER NOT NULL DEFAULT 0,
    error           TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    UNIQUE (destination_id, event_key)
);
-- A destination's sends newest first: its log and its last result.
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_destination ON notification_deliveries(destination_id, created_at, id);
-- Each destination's oldest pending send, which the relay sends next once it is due.
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_pending ON notification_deliveries(destination_id, created_at, id) WHERE status = 'pending';
-- The daily sweep's finished rows by age.
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_finished ON notification_deliveries(created_at) WHERE status != 'pending';
