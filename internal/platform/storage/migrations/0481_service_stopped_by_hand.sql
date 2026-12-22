-- When someone stopped the service's container by hand, by its machine's clock; 0 for one that runs, crashed or was left out
-- by a deploy. A deploy and a start set it back to 0.
ALTER TABLE services ADD COLUMN stopped_at INTEGER NOT NULL DEFAULT 0;
