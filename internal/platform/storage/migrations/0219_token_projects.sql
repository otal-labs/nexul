-- The projects a personal access token is held to (ADR 0249); every existing token is held to none, so it reaches every
-- project its person can.
ALTER TABLE personal_access_tokens ADD COLUMN project_ids TEXT NOT NULL DEFAULT '[]';
