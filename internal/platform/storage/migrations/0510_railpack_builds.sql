-- How a stack whose repository has no Dockerfile is built, as JSON, and what built each of its deploys (ADR 0540). Empty for
-- every stack and deploy that exists.
ALTER TABLE stacks ADD COLUMN build_railpack TEXT NOT NULL DEFAULT '';
ALTER TABLE deploys ADD COLUMN built_with TEXT NOT NULL DEFAULT '';
