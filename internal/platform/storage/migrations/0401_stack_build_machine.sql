-- The machine a stack's images are built on when that is not the one it runs on (ADR 0421). Empty for every stack that
-- exists, which goes on building where it runs.
ALTER TABLE stacks ADD COLUMN build_machine TEXT NOT NULL DEFAULT '';
