-- A stack's owner can be a role, whose holders take a week each (ADR 0355). Empty keeps every stack's owner as it is; a
-- rule's role lives in the row's rules JSON.
ALTER TABLE stack_ownership ADD COLUMN owner_role_id TEXT NOT NULL DEFAULT '';
