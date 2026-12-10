-- A test result's written part, so a ticket's test history reads without opening its thread (ADR 0251).
ALTER TABLE ticket_evidence ADD COLUMN note TEXT NOT NULL DEFAULT '';

-- Results taken from their thread message keep the rest of that message, up to its screenshots, its headings as plain lines.
UPDATE ticket_evidence SET note = (
    SELECT trim(replace(CASE WHEN instr(rest, '## Screenshot') > 0 THEN substr(rest, 1, instr(rest, '## Screenshot') - 1) ELSE rest END, '## ', ''), char(10) || ' ')
    FROM (SELECT substr(m.body, instr(m.body, char(10)) + 1) AS rest FROM messages m WHERE m.id = ticket_evidence.message_id AND instr(m.body, char(10)) > 0)
)
WHERE kind = 'test' AND message_id <> '' AND EXISTS (SELECT 1 FROM messages m WHERE m.id = ticket_evidence.message_id AND instr(m.body, char(10)) > 0);
