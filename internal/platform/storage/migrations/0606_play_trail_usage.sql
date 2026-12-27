-- The tokens each turn of a run used, and the run's total once it ended with every turn counted (ADR 0605), as JSON; NULL
-- on every run so far, whose count nobody kept.
ALTER TABLE play_trails ADD COLUMN usage TEXT;
