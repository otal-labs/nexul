-- A play's declared inputs and a run's values for them (ADR 0293); every existing play and trail has none.
ALTER TABLE plays ADD COLUMN inputs TEXT NOT NULL DEFAULT '[]';
ALTER TABLE play_trails ADD COLUMN inputs TEXT NOT NULL DEFAULT '{}';
