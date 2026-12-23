-- The backups of a stack made from the Postgres or MariaDB template (ADR 0505). They start switched off, and this migration
-- adds no row to either table.
CREATE TABLE IF NOT EXISTS stack_databases (
    stack_id      TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    -- engine and service stay known once a repository takes the template's place.
    engine        TEXT    NOT NULL,
    service       TEXT    NOT NULL,
    enabled       INTEGER NOT NULL DEFAULT 0,
    keep          INTEGER NOT NULL,
    -- next_run_at is when tonight's is due, NULL while backups are off; missed_run_at is the due time already told as missed.
    next_run_at   INTEGER,
    missed_run_at INTEGER,
    -- failing is that the last one failed and its people were told, so the next failure tells nobody again.
    failing       INTEGER NOT NULL DEFAULT 0,
    -- retried is that this night's dump met a deploy and is due once more.
    retried       INTEGER NOT NULL DEFAULT 0,
    -- tidy is that something may be left on the machine to look for: a load's half, a set-aside database, a failed dump's file.
    tidy          INTEGER NOT NULL DEFAULT 0,
    -- leftovers are the set-aside databases the last look found, as JSON.
    leftovers     TEXT    NOT NULL DEFAULT '',
    updated_at    INTEGER NOT NULL
);

-- Serves the scheduler's soonest due backup and the due batch; only switched-on ones are ever due.
CREATE INDEX IF NOT EXISTS idx_stack_databases_due ON stack_databases(next_run_at, stack_id) WHERE enabled = 1;

-- Serves looking for what is left once a machine is back.
CREATE INDEX IF NOT EXISTS idx_stack_databases_tidy ON stack_databases(stack_id) WHERE tidy = 1;

-- One dump each. A row outlives its stack on purpose: it is what the file on the machine is found and removed by.
CREATE TABLE IF NOT EXISTS stack_database_dumps (
    id           TEXT    PRIMARY KEY,
    stack_id     TEXT    NOT NULL,
    engine       TEXT    NOT NULL,
    machine      TEXT    NOT NULL,
    slug         TEXT    NOT NULL,
    file         TEXT    NOT NULL,
    -- object is the copy's name in the instance's backup bucket, empty while there is none; bucket_error is why.
    object       TEXT    NOT NULL DEFAULT '',
    bucket_error TEXT    NOT NULL DEFAULT '',
    origin       TEXT    NOT NULL CHECK (origin IN ('schedule', 'manual', 'restore')),
    status       TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    error        TEXT    NOT NULL DEFAULT '',
    says         TEXT    NOT NULL DEFAULT '',
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    -- data_bytes is how large the database itself was, which a restore needs room for.
    data_bytes   INTEGER NOT NULL DEFAULT 0,
    sha256       TEXT    NOT NULL DEFAULT '',
    tables       INTEGER NOT NULL DEFAULT 0,
    started_by   TEXT    NOT NULL DEFAULT '',
    started_at   INTEGER NOT NULL,
    ended_at     INTEGER,
    -- expires_at is set once the stack is gone: the dump goes then.
    expires_at   INTEGER
);

-- Serves a stack's dumps in the order they were made, which is the rowid's: a clock that went back must not make the newest old.
CREATE INDEX IF NOT EXISTS idx_stack_database_dumps_stack ON stack_database_dumps(stack_id);
-- Serves removing the dumps of deleted stacks once their time is over.
CREATE INDEX IF NOT EXISTS idx_stack_database_dumps_expires ON stack_database_dumps(expires_at) WHERE expires_at IS NOT NULL;
-- Serves ending what a restart cut off.
CREATE INDEX IF NOT EXISTS idx_stack_database_dumps_running ON stack_database_dumps(id) WHERE status = 'running';

CREATE TABLE IF NOT EXISTS stack_database_restores (
    id             TEXT    PRIMARY KEY,
    stack_id       TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    dump_id        TEXT    NOT NULL,
    dump_at        INTEGER NOT NULL,
    -- before_dump_id is the dump made of the data it replaced, empty when there was none to make.
    before_dump_id TEXT    NOT NULL DEFAULT '',
    step           TEXT    NOT NULL,
    status         TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    error          TEXT    NOT NULL DEFAULT '',
    says           TEXT    NOT NULL DEFAULT '',
    started_by     TEXT    NOT NULL,
    started_at     INTEGER NOT NULL,
    ended_at       INTEGER
);

-- Serves a stack's newest restores, and dropping its older ones.
CREATE INDEX IF NOT EXISTS idx_stack_database_restores_stack ON stack_database_restores(stack_id, started_at, id);
-- Serves ending what a restart cut off.
CREATE INDEX IF NOT EXISTS idx_stack_database_restores_running ON stack_database_restores(id) WHERE status = 'running';
