-- A category with both days set is a cycle (ADR 0275); '' on both is a plain category, so existing rows need no backfill.
ALTER TABLE categories ADD COLUMN starts_on TEXT NOT NULL DEFAULT '';
ALTER TABLE categories ADD COLUMN ends_on TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_categories_cycle ON categories(starts_on, ends_on) WHERE starts_on != '';
