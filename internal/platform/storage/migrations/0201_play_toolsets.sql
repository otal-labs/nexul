-- A play can narrow the MCP tools its runs are served (ADR 0220); every existing play, run and token keeps them all.
ALTER TABLE plays ADD COLUMN toolset TEXT NOT NULL DEFAULT 'full';
ALTER TABLE play_trails ADD COLUMN toolset TEXT NOT NULL DEFAULT 'full';
ALTER TABLE personal_access_tokens ADD COLUMN toolset TEXT NOT NULL DEFAULT 'full';
