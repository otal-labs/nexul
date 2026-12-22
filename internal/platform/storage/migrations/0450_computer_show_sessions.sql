-- Its owner's switch showing the sessions going on there to people who can open their project (ADR 0485); off for every computer.
ALTER TABLE pairing_computers ADD COLUMN show_sessions INTEGER NOT NULL DEFAULT 0;
