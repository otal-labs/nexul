-- rewrites rows: tickets.priority and revision, only where priority is 0 and a priority:* label names one (ADR 0572)
-- Gives each ticket with no priority the one its priority:* labels name, the highest of several, once. The
-- labels stay; updated_at stays, so no list, digest or mail takes the ticket for one just worked on; no event is written.
CREATE TEMP TABLE priority_labels (id TEXT PRIMARY KEY, level INTEGER NOT NULL);
INSERT INTO priority_labels
SELECT t.id, MAX(CASE lower(trim(l.label))
    WHEN 'priority:urgent' THEN 4 WHEN 'priority:high' THEN 3 WHEN 'priority:medium' THEN 2 WHEN 'priority:normal' THEN 2 ELSE 1 END) AS level
FROM ticket_labels l JOIN tickets t ON t.id = l.ticket_id
WHERE lower(trim(l.label)) IN ('priority:urgent', 'priority:high', 'priority:medium', 'priority:normal', 'priority:low') AND t.priority = 0
GROUP BY t.id;

INSERT INTO ticket_changes (id, ticket_id, field, from_value, to_value, actor, created_at)
SELECT lower(hex(randomblob(16))), id, 'priority', '', CASE level WHEN 4 THEN 'urgent' WHEN 3 THEN 'high' WHEN 2 THEN 'normal' ELSE 'low' END,
    '{"kind":"upgrade"}', unixepoch()
FROM priority_labels;

-- Search indexes titles and descriptions, which don't change here: its trigger steps aside, or it reads every description twice.
DROP TRIGGER tickets_fts_au;
UPDATE tickets SET revision = revision + 1, priority = (SELECT p.level FROM priority_labels p WHERE p.id = tickets.id)
WHERE id IN (SELECT id FROM priority_labels);

CREATE TRIGGER tickets_fts_au AFTER UPDATE ON tickets BEGIN
    INSERT INTO tickets_fts(tickets_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO tickets_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;

DROP TABLE priority_labels;
