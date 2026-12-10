-- The instance's backup settings, one row (ADR 0229): the S3-compatible bucket the nightly copy of the database goes
-- to and how many copies are kept. Off until an Owner switches it on; the secret key is sealed, or a secret reference
-- as typed. instance_id is made once and names every backup this instance writes, so two instances that share a
-- folder never take each other's.
CREATE TABLE IF NOT EXISTS backup_settings (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    instance_id       TEXT    NOT NULL DEFAULT '',
    enabled           INTEGER NOT NULL DEFAULT 0,
    endpoint          TEXT    NOT NULL DEFAULT '',
    region            TEXT    NOT NULL DEFAULT '',
    bucket            TEXT    NOT NULL DEFAULT '',
    prefix            TEXT    NOT NULL DEFAULT '',
    access_key_id     TEXT    NOT NULL DEFAULT '',
    secret_access_key TEXT    NOT NULL DEFAULT '',
    keep              INTEGER NOT NULL DEFAULT 7,
    updated_by        TEXT    NOT NULL DEFAULT '',
    updated_at        INTEGER NOT NULL
);

-- One row per backup of the instance database: running, then completed or failed. name is the object's name in the
-- bucket; origin is schedule, manual, or found for a copy the bucket already held.
CREATE TABLE IF NOT EXISTS backups (
    id             TEXT    PRIMARY KEY,
    name           TEXT    NOT NULL UNIQUE,
    status         TEXT    NOT NULL,
    origin         TEXT    NOT NULL,
    started_by     TEXT    NOT NULL DEFAULT '',
    size_bytes     INTEGER NOT NULL DEFAULT 0,
    sha256         TEXT    NOT NULL DEFAULT '',
    schema_version TEXT    NOT NULL DEFAULT '',
    app_version    TEXT    NOT NULL DEFAULT '',
    error          TEXT    NOT NULL DEFAULT '',
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER NOT NULL DEFAULT 0,
    verified_at    INTEGER NOT NULL DEFAULT 0
);

-- Serves the backups list, newest first with id as the tiebreaker, and the schedule's "has one started since".
CREATE INDEX IF NOT EXISTS idx_backups_started ON backups(started_at DESC, id DESC);
