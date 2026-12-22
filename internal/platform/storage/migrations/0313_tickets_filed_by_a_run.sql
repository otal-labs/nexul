-- How many tickets a run held to a narrowed toolset filed, which its cap is counted on (ADR 0341).
ALTER TABLE play_trails ADD COLUMN tickets_filed INTEGER NOT NULL DEFAULT 0;
