-- Whether the run's starter lets teammates steer it while it runs (ADR 0273); every run so far, and every new one, starts
-- with it off, so only its starter steers it, as before.
ALTER TABLE play_trails ADD COLUMN teammates_steer INTEGER NOT NULL DEFAULT 0;
