-- The instance's license settings, one row. auto_refresh is off until an owner turns it on (ADR 0216); it lives apart
-- from license_key so removing a key keeps the choice.
CREATE TABLE IF NOT EXISTS license_settings (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    auto_refresh  INTEGER NOT NULL DEFAULT 0,
    updated_by    TEXT    NOT NULL DEFAULT '',
    updated_at    INTEGER NOT NULL
);
