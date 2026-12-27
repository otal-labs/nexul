-- The provider, model and options a play's runs use as JSON (ADR 0609); NULL, as on every existing play, leaves them to the project.
ALTER TABLE plays ADD COLUMN model TEXT;
