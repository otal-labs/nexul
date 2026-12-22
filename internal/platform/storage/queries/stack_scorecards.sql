-- name: ListScorecardsSeen :many
-- Every base stack in a project, or the one stack, one project's or those linking one runbook doc, with what its scorecard failed at its last look.
SELECT s.id, s.name, p.id AS project_id, p.workspace_id, sc.failing
FROM stacks s JOIN projects p ON p.id = s.project_id LEFT JOIN stack_scorecards sc ON sc.stack_id = s.id
WHERE s.derived_from = ''
  AND (sqlc.arg(stack_id) = '' OR s.id = sqlc.arg(stack_id))
  AND (sqlc.arg(project_id) = '' OR s.project_id = sqlc.arg(project_id))
  AND (sqlc.arg(doc_id) = '' OR s.id IN (SELECT r.stack_id FROM stack_runbooks r WHERE r.doc_id = sqlc.arg(doc_id)));

-- name: AddScorecardSeen :execrows
INSERT INTO stack_scorecards (stack_id, failing, checked_at) VALUES (?, ?, ?) ON CONFLICT (stack_id) DO NOTHING;

-- name: ReplaceScorecardSeen :execrows
UPDATE stack_scorecards SET failing = sqlc.arg(failing), checked_at = sqlc.arg(checked_at)
WHERE stack_id = sqlc.arg(stack_id) AND failing = sqlc.arg(was);

-- name: ListScorecardCampaigns :many
SELECT rule, play_id, enabled FROM scorecard_campaigns WHERE project_id = ? ORDER BY rule;

-- name: AddScorecardCampaign :exec
INSERT INTO scorecard_campaigns (project_id, rule, updated_at) VALUES (?, ?, ?) ON CONFLICT (project_id, rule) DO NOTHING;

-- name: ChangeScorecardCampaign :exec
-- A null play or switch keeps the stored one, so two people changing one each both count.
UPDATE scorecard_campaigns SET play_id = COALESCE(sqlc.narg(play_id), play_id), enabled = COALESCE(sqlc.narg(enabled), enabled),
    updated_by = sqlc.arg(updated_by), updated_at = sqlc.arg(updated_at)
WHERE project_id = sqlc.arg(project_id) AND rule = sqlc.arg(rule);

-- name: GetCampaignTicket :one
SELECT ticket_id FROM scorecard_campaign_tickets WHERE stack_id = ? AND rule = ?;

-- name: SetCampaignTicket :exec
INSERT INTO scorecard_campaign_tickets (stack_id, rule, ticket_id) VALUES (?, ?, ?)
ON CONFLICT (stack_id, rule) DO UPDATE SET ticket_id = excluded.ticket_id;
