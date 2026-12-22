-- A push that still waited when its workspace was restored: what happened to its branch meanwhile was not heard, so it is not
-- deployed but shown as a deploy that did not start.
ALTER TABLE waiting_pushes ADD COLUMN missed INTEGER NOT NULL DEFAULT 0;
