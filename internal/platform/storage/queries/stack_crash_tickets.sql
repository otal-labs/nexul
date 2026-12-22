-- name: GetStackCrashTicket :one
SELECT ticket_id FROM stack_crash_tickets WHERE stack_id = ? AND subject = ?;

-- name: SetStackCrashTicket :exec
INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES (?, ?, ?)
ON CONFLICT (stack_id, subject) DO UPDATE SET ticket_id = excluded.ticket_id;

-- name: ForgetCrashTicketsOfMovedStack :exec
-- A stack that goes to another project leaves the tickets of its old one behind: its people there no longer look after it,
-- and the new project's can't open them. Run before the stack's own row changes.
DELETE FROM stack_crash_tickets WHERE stack_crash_tickets.stack_id = sqlc.arg(stack_id)
  AND EXISTS (SELECT 1 FROM stacks s WHERE s.id = sqlc.arg(stack_id) AND s.project_id IS NOT sqlc.arg(project_id));

-- name: ForgetErrorTicketsOfMovedStack :exec
UPDATE error_groups SET ticket_id = NULL WHERE error_groups.stack_id = sqlc.arg(stack_id) AND error_groups.ticket_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM stacks s WHERE s.id = sqlc.arg(stack_id) AND s.project_id IS NOT sqlc.arg(project_id));

-- name: ForgetCampaignTicketsOfMovedStack :exec
DELETE FROM scorecard_campaign_tickets WHERE scorecard_campaign_tickets.stack_id = sqlc.arg(stack_id)
  AND EXISTS (SELECT 1 FROM stacks s WHERE s.id = sqlc.arg(stack_id) AND s.project_id IS NOT sqlc.arg(project_id));
