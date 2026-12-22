-- A stack made from a bundled service template keeps the template's name and its compose file as it was then (ADR 0370).
-- Empty for every stack that exists.
ALTER TABLE stacks ADD COLUMN template TEXT NOT NULL DEFAULT '';
ALTER TABLE stacks ADD COLUMN compose_file TEXT NOT NULL DEFAULT '';
