-- name: CreateTicket :exec
INSERT INTO tickets (id, title, body, status, position, number, doc_id, project_id, category_id, type_id, developer, tester, reporter_kind, reporter_login, reporter_automation_id, reporter_automation_name, reporter_source, due_on, created_at, updated_at, finished_at, priority)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetTicket :one
-- A developer or tester is a user id, read back with its login, or a login nobody has signed in with, read back as is.
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.id = ?;

-- name: ListTicketsByPrefixAndNumber :many
-- A key repeats across workspaces, and inside one when a moved ticket keeps its number, so every match comes back.
-- CROSS JOIN starts from the few projects with the prefix; the planner otherwise walks every ticket there is.
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login,
       workspaces.id AS workspace_id, workspaces.slug AS workspace_slug
FROM projects
CROSS JOIN tickets ON tickets.project_id = projects.id
LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
JOIN workspaces ON workspaces.id = projects.workspace_id
WHERE projects.prefix = ? AND tickets.number = ?
ORDER BY workspaces.slug, tickets.created_at;

-- name: ListTickets :many
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
ORDER BY tickets.created_at;

-- name: ListTicketsByIDs :many
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.id IN (sqlc.slice('ids'));

-- name: ListTicketsByDoc :many
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.doc_id = ? ORDER BY tickets.created_at;

-- name: OpenFeedbackTicketForDoc :one
SELECT t.id FROM tickets t
JOIN ticket_labels l ON l.ticket_id = t.id AND l.label = sqlc.arg(label)
LEFT JOIN statuses s ON s.id = t.status
WHERE t.project_id = sqlc.arg(project_id) AND t.doc_id = sqlc.arg(doc_id) AND COALESCE(s.kind, '') != 'done' AND t.finished_at IS NULL
ORDER BY t.created_at, t.id LIMIT 1;

-- name: ListTicketsByProject :many
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.project_id = ? ORDER BY tickets.created_at;

-- name: ListTicketsByProjectWithoutBody :many
-- Every ticket column but body, which stays unread; body comes back empty. with_done 0 leaves out the done-stage columns.
SELECT tickets.id, tickets.title, CAST('' AS TEXT) AS body, tickets.status, tickets.doc_id, tickets.developer, tickets.created_at, tickets.updated_at,
       tickets.project_id, tickets.category_id, tickets.type_id, tickets.finished_at, tickets.position, tickets.number, tickets.tester,
       tickets.reporter_kind, tickets.reporter_login, tickets.reporter_automation_id, tickets.reporter_automation_name, tickets.reporter_source, tickets.due_on,
       tickets.priority, tickets.claim_id, tickets.claimed_by, tickets.claimed_until, tickets.revision,
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.project_id = sqlc.arg(project_id)
  AND (CAST(sqlc.arg(with_done) AS INTEGER) = 1 OR tickets.status NOT IN (SELECT statuses.id FROM statuses WHERE statuses.project_id = sqlc.arg(project_id) AND statuses.kind = 'done'))
ORDER BY tickets.created_at;

-- name: ListTicketsByIDsWithoutBody :many
-- The same columns as ListTicketsByProjectWithoutBody, which shares its row mapping.
SELECT tickets.id, tickets.title, CAST('' AS TEXT) AS body, tickets.status, tickets.doc_id, tickets.developer, tickets.created_at, tickets.updated_at,
       tickets.project_id, tickets.category_id, tickets.type_id, tickets.finished_at, tickets.position, tickets.number, tickets.tester,
       tickets.reporter_kind, tickets.reporter_login, tickets.reporter_automation_id, tickets.reporter_automation_name, tickets.reporter_source, tickets.due_on,
       tickets.priority, tickets.claim_id, tickets.claimed_by, tickets.claimed_until, tickets.revision,
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.id IN (sqlc.slice('ids'));

-- name: GetTicketStatusAndCategory :one
SELECT status, category_id, project_id, revision FROM tickets WHERE id = ?;

-- name: UpdateTicketStatus :execrows
UPDATE tickets SET revision = revision + 1, status = ?, position = ?, updated_at = ? WHERE id = ?;

-- name: SetTicketPosition :execrows
UPDATE tickets SET revision = revision + 1, position = ?, updated_at = ? WHERE id = ?;

-- name: MakeRoomAtTicketPosition :exec
-- An occupied slot pushes the cards at and after it down one, so interleaved reorders never leave two cards on one slot.
UPDATE tickets SET position = tickets.position + 1
WHERE tickets.status = sqlc.arg(status) AND tickets.category_id IS sqlc.arg(category_id) AND tickets.position >= sqlc.arg(position) AND tickets.id != sqlc.arg(id)
  AND EXISTS (SELECT 1 FROM tickets o WHERE o.status = sqlc.arg(status) AND o.category_id IS sqlc.arg(category_id) AND o.position = sqlc.arg(position) AND o.id != sqlc.arg(id));

-- name: ListTicketCell :many
-- The other cards of a column cell in the order the board shows them.
SELECT id, position FROM tickets WHERE status = ? AND category_id IS ? AND id != ? ORDER BY position, created_at, id;

-- name: ShiftTickets :exec
UPDATE tickets SET position = position + sqlc.arg(by) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MaxTicketPositionInPair :one
SELECT MAX(position) FROM tickets WHERE status = ? AND category_id IS ?;

-- name: LastTicketNumber :one
-- The counter of the project, which outlives its tickets; a ticket of no project follows the highest of those.
SELECT CAST(COALESCE((SELECT last_ticket_number FROM projects WHERE projects.id = sqlc.arg(project_id)),
    (SELECT MAX(number) FROM tickets WHERE project_id IS NULL), 0) AS INTEGER) AS number;

-- name: DeleteTicket :execrows
DELETE FROM tickets WHERE id = ?;

-- name: ListTicketPRLinks :many
SELECT pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state FROM ticket_pr_links WHERE ticket_id = ? ORDER BY linked_at;

-- name: ListTicketPRLinksBatch :many
SELECT ticket_id, pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state FROM ticket_pr_links WHERE ticket_id IN (sqlc.slice('ids')) ORDER BY linked_at;

-- name: SearchTicketPRLinksInWorkspace :many
SELECT l.ticket_id, t.project_id, l.pr_owner, l.pr_repo, l.pr_number, l.pr_title, l.linked_at
FROM ticket_pr_links l JOIN tickets t ON t.id = l.ticket_id JOIN projects p ON p.id = t.project_id
WHERE p.workspace_id = sqlc.arg(workspace_id) AND instr(folded(l.pr_title), sqlc.arg(needle)) > 0
  AND (sqlc.arg(all_projects) OR p.id IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
ORDER BY l.linked_at DESC, l.pr_number DESC
LIMIT sqlc.arg(row_limit);

-- name: ListTicketIDsByPR :many
SELECT ticket_id FROM ticket_pr_links WHERE pr_owner = ? AND pr_repo = ? AND pr_number = ?;

-- name: ListTicketOpenPRNumbers :many
SELECT DISTINCT pr_number FROM ticket_pr_links WHERE pr_owner = ? AND pr_repo = ? AND pr_state = 'open' ORDER BY pr_number;

-- name: UpdateTicketPRState :exec
UPDATE ticket_pr_links SET pr_state = ? WHERE pr_owner = ? AND pr_repo = ? AND pr_number = ?;

-- name: SetTicketFinishedAt :execrows
-- The rule is asked again in the write: a pull request unlinked or reopened since the use-case read them decides too.
UPDATE tickets SET finished_at = ? WHERE id = ? AND finished_at IS NULL
  AND EXISTS (SELECT 1 FROM ticket_pr_links l WHERE l.ticket_id = tickets.id AND l.pr_state = 'merged')
  AND NOT EXISTS (SELECT 1 FROM ticket_pr_links l WHERE l.ticket_id = tickets.id AND l.pr_state = 'open');

-- name: ClearTicketFinishedAt :execrows
UPDATE tickets SET finished_at = NULL WHERE id = ? AND finished_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM ticket_pr_links l WHERE l.ticket_id = tickets.id AND l.pr_state = 'merged');

-- name: ListTicketBranchLinks :many
SELECT branch_owner, branch_repo, branch_name FROM ticket_branch_links WHERE ticket_id = ? ORDER BY linked_at;

-- name: CategoryInProject :one
SELECT COUNT(*) FROM categories WHERE id = ? AND project_id = ?;

-- name: TicketTypeInProject :one
SELECT COUNT(*) FROM ticket_types WHERE id = ? AND project_id = ?;

-- name: UpdateTicketType :execrows
UPDATE tickets SET revision = revision + 1, type_id = ?, updated_at = ? WHERE id = ?;

-- name: UpdateTicketDeveloper :execrows
UPDATE tickets SET revision = revision + 1, developer = ?, updated_at = ? WHERE id = ?;

-- name: UpdateTicketTester :execrows
UPDATE tickets SET revision = revision + 1, tester = ?, updated_at = ? WHERE id = ?;

-- name: ClaimTicketDeveloperLogin :exec
UPDATE tickets SET developer = sqlc.arg(user_id) WHERE lower(developer) = lower(sqlc.arg(login));

-- name: ClaimTicketTesterLogin :exec
UPDATE tickets SET tester = sqlc.arg(user_id) WHERE lower(tester) = lower(sqlc.arg(login));

-- name: UpdateTicketTitleBody :one
-- A NULL title or body keeps the stored one.
UPDATE tickets SET revision = revision + 1, title = COALESCE(sqlc.narg(title), title), body = COALESCE(sqlc.narg(body), body), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id)
RETURNING title, body;

-- name: UpdateTicketDoc :execrows
UPDATE tickets SET revision = revision + 1, doc_id = ?, updated_at = ? WHERE id = ?;

-- name: MoveTicketCategory :execrows
UPDATE tickets SET revision = revision + 1, category_id = ?, position = ?, updated_at = ? WHERE id = ?;

-- name: AddTicketLabel :execrows
INSERT INTO ticket_labels (ticket_id, label) VALUES (?, ?)
ON CONFLICT(ticket_id, label) DO NOTHING;

-- name: RemoveTicketLabel :execrows
DELETE FROM ticket_labels WHERE ticket_id = ? AND label = ?;

-- name: BumpTicketRevision :exec
-- For a change to the ticket kept outside its row, such as a label.
UPDATE tickets SET revision = revision + 1 WHERE id = ?;

-- name: ListTicketLabels :many
SELECT label FROM ticket_labels WHERE ticket_id = ? ORDER BY label;

-- name: ListTicketProjects :many
SELECT id, project_id FROM tickets WHERE id IN (sqlc.slice('ids'));

-- name: ListTicketPlaces :many
SELECT t.id, p.id AS project_id, p.workspace_id FROM tickets t JOIN projects p ON p.id = t.project_id
WHERE t.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListTicketKeys :many
SELECT tickets.id, projects.prefix, tickets.number, tickets.title
FROM tickets JOIN projects ON projects.id = tickets.project_id
WHERE tickets.id IN (sqlc.slice('ids'));

-- name: ListTicketLabelsForTickets :many
SELECT ticket_id, label FROM ticket_labels WHERE ticket_id IN (sqlc.slice('ids')) ORDER BY label;

-- name: ListAllTicketLabels :many
SELECT ticket_id, label FROM ticket_labels ORDER BY label;

-- name: ListReadableLabelNames :many
-- The distinct labels on tickets in the readable projects, or in every project when all_projects is set.
-- CROSS JOIN keeps the projects' tickets first, read from an index alone: a ticket's own row carries its body.
SELECT label FROM ticket_labels WHERE sqlc.arg(all_projects)
UNION
SELECT ticket_labels.label FROM tickets CROSS JOIN ticket_labels ON ticket_labels.ticket_id = tickets.id
WHERE tickets.project_id IN (SELECT value FROM json_each(sqlc.arg(readable)))
ORDER BY 1;

-- name: ListTicketLabelsByProject :many
SELECT ticket_id, label FROM ticket_labels WHERE ticket_id IN (SELECT id FROM tickets WHERE project_id = ?) ORDER BY label;

-- name: SetLabelColor :exec
INSERT INTO label_colors (project_id, label, color, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(project_id, label) DO UPDATE SET color = excluded.color, updated_at = excluded.updated_at;

-- name: ListLabelColors :many
SELECT label, color FROM label_colors WHERE project_id = ? AND label IN (SELECT value FROM json_each(sqlc.arg(labels)));

-- name: ListProjectColoredLabels :many
SELECT label FROM label_colors WHERE project_id = ?;

-- name: DeleteUnusedLabelColor :execrows
DELETE FROM label_colors WHERE label_colors.project_id = sqlc.arg(project_id) AND label_colors.label = sqlc.arg(label)
  AND NOT EXISTS (SELECT 1 FROM ticket_labels JOIN tickets ON tickets.id = ticket_labels.ticket_id
                  WHERE tickets.project_id = sqlc.arg(project_id) AND ticket_labels.label = sqlc.arg(label));

-- name: UpdateTicketDueOn :execrows
UPDATE tickets SET revision = revision + 1, due_on = ?, updated_at = ? WHERE id = ?;

-- name: UpdateTicketPriority :execrows
UPDATE tickets SET revision = revision + 1, priority = ?, updated_at = ? WHERE id = ?;

-- name: TakeTicketClaim :execrows
-- Takes the claim under a new id unless another is live: none is held, or the one held lapsed (ADR 0260); an assigned run
-- waiting there, or any run being dispatched, is an agent already on it, so it refuses too (ADR 0281).
UPDATE tickets SET claim_id = sqlc.arg(claim_id), claimed_by = sqlc.arg(claimed_by), claimed_until = sqlc.arg(claimed_until)
WHERE tickets.id = sqlc.arg(id) AND (claimed_until IS NULL OR claimed_until <= sqlc.arg(now))
  AND NOT EXISTS (SELECT 1 FROM play_queue pq WHERE pq.target_type = 'ticket' AND pq.target_id = tickets.id AND (pq.status = 'dispatching' OR pq.status = 'queued' AND pq.moment = 'ticket.assigned'));

-- name: RenewTicketClaim :execrows
-- Moves the lease on only for the id the ticket's claim holds and its own holder, so an id is never adopted.
UPDATE tickets SET claimed_until = sqlc.arg(claimed_until)
WHERE id = sqlc.arg(id) AND claim_id != '' AND claim_id = sqlc.arg(claim_id) AND claimed_by = sqlc.arg(claimed_by);

-- name: ReleaseTicketClaim :execrows
UPDATE tickets SET claim_id = '', claimed_by = '', claimed_until = NULL WHERE id = ? AND claim_id != '';

-- name: ListLapsingTicketClaims :many
SELECT id FROM tickets WHERE claimed_until IS NOT NULL AND claimed_until <= ?;

-- name: LapseTicketClaims :exec
-- A lapsed claim keeps its holder, which puts the ticket in their Needs you lane, until someone releases or retakes it.
UPDATE tickets SET claimed_until = NULL WHERE claimed_until IS NOT NULL AND claimed_until <= ?;

-- name: NextTicketClaimDeadline :one
SELECT MIN(claimed_until) FROM tickets WHERE claimed_until IS NOT NULL;

-- name: ListTicketsDueBetween :many
-- Due tickets in one workspace's projects, limited to the readable set unless the caller reads them all; the explicit non-empty test is what lets idx_tickets_due_on serve the range.
SELECT sqlc.embed(tickets),
       CAST(COALESCE(d.id, '') AS TEXT) AS developer_id, CAST(COALESCE(d.login, tickets.developer) AS TEXT) AS developer_login,
       CAST(COALESCE(te.id, '') AS TEXT) AS tester_id, CAST(COALESCE(te.login, tickets.tester) AS TEXT) AS tester_login
FROM tickets LEFT JOIN users d ON d.id = tickets.developer LEFT JOIN users te ON te.id = tickets.tester
WHERE tickets.due_on != '' AND tickets.due_on >= sqlc.arg(from_on) AND tickets.due_on <= sqlc.arg(to_on)
  AND tickets.project_id IN (SELECT id FROM projects WHERE workspace_id = sqlc.arg(workspace_id))
  AND (sqlc.arg(all_projects) OR tickets.project_id IN (SELECT value FROM json_each(sqlc.arg(readable))))
ORDER BY tickets.due_on, tickets.id;

-- name: CountProjectTicketsByStatus :many
SELECT status AS name, COUNT(*) AS n FROM tickets WHERE project_id = ? GROUP BY status;

-- name: CountProjectTicketsByCategory :many
SELECT CAST(t.category_id AS TEXT) AS name, COUNT(*) AS n, CAST(COALESCE(SUM(s.kind = 'done'), 0) AS INTEGER) AS done
FROM tickets t LEFT JOIN statuses s ON s.id = t.status
WHERE t.project_id = ? AND t.category_id IS NOT NULL AND t.category_id != ''
  -- A merged duplicate is no work of its cycle, open or done (ADR 0265).
  AND t.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')
GROUP BY t.category_id;

-- name: CountProjectTicketsByType :many
SELECT CAST(type_id AS TEXT) AS name, COUNT(*) AS n FROM tickets WHERE project_id = ? AND type_id IS NOT NULL AND type_id != '' GROUP BY type_id;

-- name: CountProjectTicketsByLabel :many
SELECT ticket_labels.label AS name, COUNT(*) AS n FROM ticket_labels JOIN tickets ON tickets.id = ticket_labels.ticket_id WHERE tickets.project_id = ? GROUP BY ticket_labels.label;


-- name: ListTicketHeadsByIDs :many
-- What a search hit shows of each ticket, for many in one read; never the body.
SELECT id, title, status, number, CAST(COALESCE(project_id, '') AS TEXT) AS project_id, CAST(COALESCE(type_id, '') AS TEXT) AS type_id, developer, updated_at
FROM tickets WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));
