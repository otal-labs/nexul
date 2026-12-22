-- Serves MaxTicketNumberInProject, the next number of every ticket filed: the index's last entry for the project, inside
-- the write, where it read every ticket of the project before.
CREATE INDEX IF NOT EXISTS idx_tickets_project_number ON tickets(project_id, number);
