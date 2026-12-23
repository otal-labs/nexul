-- The repository a deploy built from, as owner/name, so that a rollback never asks another one for its commit. Unknown is '', as
-- for every deploy that exists, and for one that starts an image.
ALTER TABLE deploys ADD COLUMN repository TEXT NOT NULL DEFAULT '';
