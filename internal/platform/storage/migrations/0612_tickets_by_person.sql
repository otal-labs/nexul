-- Serve openOfPerson, the open tickets a person develops or tests, behind the Needs you lane and the waiting list of every page.
CREATE INDEX IF NOT EXISTS idx_tickets_developer_status ON tickets(developer, status);
CREATE INDEX IF NOT EXISTS idx_tickets_tester_status ON tickets(tester, status);
