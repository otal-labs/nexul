-- The provider, model and options a play's runs use (ADR 0609); every existing play has none, so its runs pick as before.
ALTER TABLE plays ADD COLUMN model TEXT NOT NULL DEFAULT '{}';
