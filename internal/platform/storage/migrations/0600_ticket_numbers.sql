-- rewrites rows: each project's last_ticket_number starts at the highest number the project is known to have used (ADR 0598).
-- A project's highest number plus one was the next ticket's before, so deleting the newest gave its number away.
ALTER TABLE projects ADD COLUMN last_ticket_number INTEGER NOT NULL DEFAULT 0;

WITH used AS (
    SELECT project_id, MAX(n) AS n FROM (
        SELECT project_id, number AS n FROM tickets WHERE project_id IS NOT NULL
        -- The kept events carry each ticket as it was, so they still know one deleted or moved away since.
        UNION ALL
        SELECT json_extract(body, '$.ticket.project_id'), json_extract(body, '$.ticket.number')
        FROM (SELECT CAST(payload AS TEXT) AS body FROM outbox WHERE topic >= 'ticket.' AND topic < 'ticket/') WHERE json_valid(body)
        -- Both keep the key a ticket had. A ticket of a project without a prefix is written by its id, whose first dash comes later.
        UNION ALL
        SELECT project_id, CAST(substr(ticket_key, instr(ticket_key, '-') + 1) AS INTEGER) FROM play_cases WHERE instr(ticket_key, '-') BETWEEN 3 AND 6
        UNION ALL
        SELECT project_id, CAST(substr(ticket_key, instr(ticket_key, '-') + 1) AS INTEGER) FROM memory_proposals WHERE instr(ticket_key, '-') BETWEEN 3 AND 6
    ) GROUP BY project_id
)
UPDATE projects SET last_ticket_number = (SELECT n FROM used WHERE used.project_id = projects.id)
WHERE id IN (SELECT project_id FROM used WHERE n > 0);

-- The counter follows every way a ticket gets a number in a project, inside the write that gives it, and never goes down.
CREATE TRIGGER tickets_number_ai AFTER INSERT ON tickets WHEN new.project_id IS NOT NULL BEGIN
    UPDATE projects SET last_ticket_number = new.number WHERE id = new.project_id AND last_ticket_number < new.number;
END;
CREATE TRIGGER tickets_number_au AFTER UPDATE OF project_id, number ON tickets WHEN new.project_id IS NOT NULL BEGIN
    UPDATE projects SET last_ticket_number = new.number WHERE id = new.project_id AND last_ticket_number < new.number;
END;
