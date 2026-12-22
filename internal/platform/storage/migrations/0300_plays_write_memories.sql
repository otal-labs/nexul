-- Whether a play's narrowed runs may write memories rather than only propose them (ADR 0340). NULL is a play from before
-- the switch, which plays.WroteMemories answers for: no stored play is rewritten.
ALTER TABLE plays ADD COLUMN writes_memories INTEGER;
ALTER TABLE play_trails ADD COLUMN writes_memories INTEGER NOT NULL DEFAULT 0;
ALTER TABLE personal_access_tokens ADD COLUMN writes_memories INTEGER NOT NULL DEFAULT 0;
