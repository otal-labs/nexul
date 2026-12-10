-- Each test result and agent note a ticket gathers, with the pull request heads it was recorded on (ADR 0225).
CREATE TABLE IF NOT EXISTS ticket_evidence (
    id          TEXT    PRIMARY KEY,
    ticket_id   TEXT    NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('test', 'note')),
    passed      INTEGER NOT NULL DEFAULT 0,
    by_agent    INTEGER NOT NULL DEFAULT 0,
    author      TEXT    NOT NULL DEFAULT '',
    summary     TEXT    NOT NULL DEFAULT '',
    heads       TEXT    NOT NULL DEFAULT '',
    message_id  TEXT    NOT NULL DEFAULT '',
    attachments TEXT    NOT NULL DEFAULT '[]',
    created_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ticket_evidence_ticket ON ticket_evidence(ticket_id, kind, created_at);

-- Notes already on ticket threads; the heads they were written on were never kept, so they read as stale.
INSERT OR IGNORE INTO ticket_evidence (id, ticket_id, kind, by_agent, author, summary, message_id, attachments, created_at)
SELECT 'note-' || m.id, c.ticket_id, 'note', 1, COALESCE((SELECT login FROM users WHERE id = m.author_id), ''), m.body, m.id,
       json_array(m.attachment_id), m.created_at
FROM messages m JOIN conversations c ON c.id = m.conversation_id
WHERE c.ticket_id IS NOT NULL AND m.author_kind = 'agent' AND m.attachment_id IS NOT NULL AND m.deleted_at IS NULL;

-- Test results already posted to ticket threads, matched case-sensitively on the first line against every heading the
-- testing step has written for its author: a person's "Passed by alice[ on http…]" and "Test failed", and an agent's
-- "Passed by Nexul · from alice[ on http…]" and "Test failed by Nexul · from alice" ("· for" in older ones), with or
-- without the Verified by AI mark; char(1) stands in for the agent's signature.
INSERT OR IGNORE INTO ticket_evidence (id, ticket_id, kind, passed, by_agent, author, summary, message_id, created_at)
SELECT 'test-' || id, ticket_id, 'test', substr(n, 1, 10) = 'Passed by ', agent, login, line, id, created_at FROM (
    SELECT *,
           n IN ('Passed by ' || char(1), 'Test failed by ' || char(1))
             OR substr(n, 1, length('Passed by ' || char(1) || ' on http')) = 'Passed by ' || char(1) || ' on http' AS agent,
           NOT marked AND (h = 'Passed by ' || login OR h = 'Test failed'
             OR substr(h, 1, length('Passed by ' || login || ' on http')) = 'Passed by ' || login || ' on http') AS person
    FROM (
        SELECT *, replace(replace(h, 'Nexul · from ' || login, char(1)), 'Nexul · for ' || login, char(1)) AS n FROM (
            SELECT *, CASE WHEN marked THEN substr(line, length('**Verified by AI** · ') + 1) ELSE line END AS h FROM (
                SELECT *, substr(line, 1, length('**Verified by AI** · ')) = '**Verified by AI** · ' AS marked FROM (
                    SELECT m.id, c.ticket_id, m.created_at, COALESCE(u.login, m.author_id) AS login,
                           substr(m.body, 1, instr(m.body || char(10), char(10)) - 1) AS line
                    FROM messages m JOIN conversations c ON c.id = m.conversation_id LEFT JOIN users u ON u.id = m.author_id
                    WHERE c.ticket_id IS NOT NULL AND m.deleted_at IS NULL AND m.author_kind = 'user'
                )
            )
        )
    )
)
WHERE agent OR person;
