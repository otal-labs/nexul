-- When whoever set a rotation was told that nobody is on it any more; 0 while somebody is, or nobody was told yet.
ALTER TABLE on_call_rotations ADD COLUMN empty_told_at INTEGER NOT NULL DEFAULT 0;
