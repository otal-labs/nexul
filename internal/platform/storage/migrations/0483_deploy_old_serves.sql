-- A failed deploy that never took the version before it down, so that a rollback knows which version is up. Unknown is 0, as for
-- every deploy that exists.
ALTER TABLE deploys ADD COLUMN old_serves INTEGER NOT NULL DEFAULT 0;
