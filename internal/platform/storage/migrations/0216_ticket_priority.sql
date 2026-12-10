-- A ticket's priority as a rank: 0 none, 1 low, 2 normal, 3 high, 4 urgent; every existing ticket keeps none.
ALTER TABLE tickets ADD COLUMN priority INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4);
-- Serves ticket_list's priority order and filter inside a project, highest first then oldest.
CREATE INDEX IF NOT EXISTS idx_tickets_project_priority ON tickets(project_id, priority DESC, created_at, id);
