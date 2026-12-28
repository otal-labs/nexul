-- Where the days a what-shipped notice counted begin (ADR 0247); NULL on every other kind and on those filed before this.
ALTER TABLE notifications ADD COLUMN covers_since INTEGER;
