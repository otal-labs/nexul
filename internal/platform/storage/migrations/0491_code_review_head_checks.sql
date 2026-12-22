-- When a connected git host was asked for the checks kept on a review (ADR 0525), in milliseconds: they are its answer whole, so an
-- older answer that comes late changes nothing. 0 for GitHub's, which come one by one and are ordered by their ids.
ALTER TABLE code_reviews ADD COLUMN checks_asked_at INTEGER NOT NULL DEFAULT 0;
