-- rewrites rows: a ticket moved to another workspace left its thread behind, so its messages went to the old one's automations.
UPDATE conversations SET workspace_id = (
    SELECT p.workspace_id FROM tickets t JOIN projects p ON p.id = t.project_id WHERE t.id = conversations.ticket_id
)
WHERE kind = 'ticket_thread' AND EXISTS (
    SELECT 1 FROM tickets t JOIN projects p ON p.id = t.project_id
    WHERE t.id = conversations.ticket_id AND p.workspace_id <> conversations.workspace_id
);
