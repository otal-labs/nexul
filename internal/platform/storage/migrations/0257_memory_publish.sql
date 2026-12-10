-- A memory's published copy, the one agents read (ADR 0294); the row's own columns are the working copy a save writes.
-- published_version 0 means never published. Every memory that exists today was live, so it starts published as it is.
ALTER TABLE memories ADD COLUMN published_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memories ADD COLUMN published_title TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN published_when_to_use TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN published_body TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN published_always_included INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memories ADD COLUMN published_footer INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memories ADD COLUMN published_by TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN published_at INTEGER NOT NULL DEFAULT 0;

UPDATE memories SET published_version = version, published_title = title, published_when_to_use = when_to_use,
    published_body = body, published_always_included = always_included, published_footer = footer, published_by = updated_by, published_at = updated_at;

-- A project whose memory changes wait for a person to publish them; no row, the default, publishes every save at once.
CREATE TABLE IF NOT EXISTS memory_review_projects (
    project_id   TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    turned_on_by TEXT    NOT NULL DEFAULT '',
    turned_on_at INTEGER NOT NULL
);
