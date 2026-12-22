-- The one stretch in which uptime checks could not reach most hostnames while their machines were up (ADR 0360), and no
-- row outside one: when it began to hold their episodes back, and when that ended while the stretch went on. Kept, so a
-- restart neither tells the Owners again nor holds anything back twice.
CREATE TABLE IF NOT EXISTS stack_check_pause (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    paused_at   INTEGER NOT NULL,
    ended_at    INTEGER
);
