-- The machine an imported stack's containers were left on when it was moved before its first deploy (ADR 0480). Empty for
-- every stack that exists: one moved before this column is known by nothing.
ALTER TABLE stacks ADD COLUMN containers_machine TEXT NOT NULL DEFAULT '';
