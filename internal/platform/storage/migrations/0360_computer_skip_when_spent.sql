-- Its owner's switch passing a computer over while its provider has no usage left (ADR 0400); off for every computer.
ALTER TABLE pairing_computers ADD COLUMN skip_when_spent INTEGER NOT NULL DEFAULT 0;
