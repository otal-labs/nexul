-- rewrites rows: marks each version saved after its memory was last published as a draft, since no person published it.
-- Set on a version no person published, so one that a later publish leaves below the published copy stays its author's
-- (ADR 0294). An older version already below it reads 0: whether it was ever published was not kept.
ALTER TABLE memory_versions ADD COLUMN draft INTEGER NOT NULL DEFAULT 0;
UPDATE memory_versions SET draft = 1 WHERE version > (SELECT m.published_version FROM memories m WHERE m.id = memory_versions.memory_id);
