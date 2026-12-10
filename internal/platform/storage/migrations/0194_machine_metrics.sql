-- A machine's disk rule: off on every machine until someone who manages it turns it on. disk_alert_since is when its
-- disk went over the rule, NULL while it is under; a machine holds at most one open episode that way.
ALTER TABLE machines ADD COLUMN disk_alert INTEGER NOT NULL DEFAULT 0;
ALTER TABLE machines ADD COLUMN disk_alert_since INTEGER;

-- One sample per machine per minute, in bytes: a second runner on the machine replaces the minute rather than adding a
-- row, and each insert drops the machine's samples older than 7 days, so a machine holds at most 10,080 rows.
-- memory_total is 0 for a host that reports no memory. The primary key serves every read: one machine's range.
CREATE TABLE IF NOT EXISTS machine_metrics (
    machine_id   TEXT    NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    minute       INTEGER NOT NULL,
    disk_used    INTEGER NOT NULL,
    disk_total   INTEGER NOT NULL,
    memory_used  INTEGER NOT NULL,
    memory_total INTEGER NOT NULL,
    PRIMARY KEY (machine_id, minute)
) WITHOUT ROWID;
