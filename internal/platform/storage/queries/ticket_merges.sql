-- name: GetTicketMerge :one
SELECT * FROM ticket_merges WHERE ticket_id = ?;

-- name: ListTicketMergeEndsFrom :many
SELECT CAST(CASE m.state WHEN 'merged' THEN 'merged_into' ELSE 'merge_proposed' END AS TEXT) AS kind, m.into_id,
  t.project_id, t.number, t.title, t.status, p.prefix, s.kind AS stage, t.finished_at
FROM ticket_merges m
JOIN tickets t ON t.id = m.into_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE m.ticket_id = ?;

-- name: ListTicketMergeEndsTo :many
SELECT m.ticket_id, t.project_id, t.number, t.title, t.status, p.prefix, s.kind AS stage, t.finished_at
FROM ticket_merges m
JOIN tickets t ON t.id = m.ticket_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE m.into_id = ? AND m.state = 'merged'
ORDER BY m.merged_at, m.ticket_id;

-- name: ProposeTicketMerge :execrows
-- A merged ticket keeps its merge: a proposal never replaces one.
INSERT INTO ticket_merges (ticket_id, into_id, state, proposed_by, created_at) VALUES (?, ?, 'proposed', ?, ?)
ON CONFLICT (ticket_id) DO UPDATE SET into_id = excluded.into_id, proposed_by = excluded.proposed_by, created_at = excluded.created_at
WHERE ticket_merges.state = 'proposed';

-- name: DeleteTicketMergeProposal :execrows
DELETE FROM ticket_merges WHERE ticket_id = ? AND state = 'proposed';

-- name: RecordTicketMerge :exec
INSERT INTO ticket_merges (ticket_id, into_id, state, merged_by, created_at, merged_at, moved) VALUES (?, ?, 'merged', ?, ?, ?, ?)
ON CONFLICT (ticket_id) DO UPDATE SET into_id = excluded.into_id, state = 'merged', merged_by = excluded.merged_by,
  merged_at = excluded.merged_at, moved = excluded.moved;

-- name: DeleteTicketMerge :execrows
DELETE FROM ticket_merges WHERE ticket_id = ? AND state = 'merged';

-- name: FirstDoneStatus :one
SELECT id FROM statuses WHERE project_id = ? AND kind = 'done' ORDER BY position, id LIMIT 1;

-- name: GetTicketThreadID :one
SELECT id FROM conversations WHERE ticket_id = ?;

-- name: CopyTicketThread :exec
-- The survivor's thread when it had none: its own project's workspace, the folded thread's kind and creator.
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at)
SELECT sqlc.arg(id), COALESCE((SELECT p.workspace_id FROM tickets t JOIN projects p ON p.id = t.project_id WHERE t.id = sqlc.arg(ticket_id)), c.workspace_id),
       c.kind, sqlc.arg(ticket_id), c.created_by, sqlc.arg(at), sqlc.arg(at) FROM conversations c WHERE c.id = sqlc.arg(from_id);

-- name: MoveThreadMessages :many
UPDATE messages SET conversation_id = sqlc.arg(to_id) WHERE conversation_id = sqlc.arg(from_id) RETURNING id;

-- name: MoveThreadMessagesBack :exec
UPDATE messages SET conversation_id = sqlc.arg(to_id) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MoveThreadFiles :many
UPDATE attachments SET conversation_id = sqlc.arg(to_id) WHERE conversation_id = sqlc.arg(from_id) RETURNING id;

-- name: MoveThreadFilesBack :exec
UPDATE attachments SET conversation_id = sqlc.arg(to_id) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: CopyThreadParticipants :many
INSERT INTO conversation_participants (conversation_id, user_id, created_at)
SELECT sqlc.arg(to_id), p.user_id, p.created_at FROM conversation_participants p WHERE p.conversation_id = sqlc.arg(from_id)
ON CONFLICT (conversation_id, user_id) DO NOTHING RETURNING user_id;

-- name: DeleteThreadParticipants :exec
-- Someone the merge added who has posted on the survivor since stays in its thread.
DELETE FROM conversation_participants WHERE conversation_participants.conversation_id = sqlc.arg(conversation_id)
  AND conversation_participants.user_id IN (SELECT value FROM json_each(sqlc.arg(ids)))
  AND conversation_participants.user_id NOT IN (SELECT m.author_id FROM messages m WHERE m.conversation_id = sqlc.arg(conversation_id));

-- name: RetagTicketNotes :exec
UPDATE ticket_notes_fts SET ticket_id = sqlc.arg(ticket_id) WHERE attachment_id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MoveTicketFiles :many
UPDATE attachments SET ticket_id = sqlc.arg(to_id) WHERE ticket_id = sqlc.arg(from_id) RETURNING id;

-- name: MoveTicketFilesBack :exec
UPDATE attachments SET ticket_id = sqlc.arg(to_id) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MoveTicketEvidence :many
UPDATE ticket_evidence SET ticket_id = sqlc.arg(to_id) WHERE ticket_id = sqlc.arg(from_id) RETURNING id;

-- name: MoveTicketEvidenceBack :exec
UPDATE ticket_evidence SET ticket_id = sqlc.arg(to_id) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListTicketPRLinkRows :many
SELECT * FROM ticket_pr_links WHERE ticket_id = ? ORDER BY linked_at, pr_owner, pr_repo, pr_number;

-- name: PutTicketPRLinkRow :execrows
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state, linked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(ticket_id, pr_owner, pr_repo, pr_number) DO NOTHING;

-- name: DeleteTicketPRLinks :exec
DELETE FROM ticket_pr_links WHERE ticket_id = ?;

-- name: ListTicketBranchLinkRows :many
SELECT * FROM ticket_branch_links WHERE ticket_id = ? ORDER BY linked_at, branch_owner, branch_repo, branch_name;

-- name: PutTicketBranchLinkRow :execrows
INSERT INTO ticket_branch_links (ticket_id, branch_owner, branch_repo, branch_name, linked_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(ticket_id, branch_owner, branch_repo, branch_name) DO NOTHING;

-- name: DeleteTicketBranchLinks :exec
DELETE FROM ticket_branch_links WHERE ticket_id = ?;

-- name: CopyTicketLabels :many
INSERT INTO ticket_labels (ticket_id, label)
SELECT sqlc.arg(to_id), l.label FROM ticket_labels l WHERE l.ticket_id = sqlc.arg(from_id)
ON CONFLICT (ticket_id, label) DO NOTHING RETURNING label;

-- name: DeleteTicketLabelsIn :exec
DELETE FROM ticket_labels WHERE ticket_id = sqlc.arg(ticket_id) AND label IN (SELECT value FROM json_each(sqlc.arg(labels)));

-- name: ListTicketLinksToMerge :many
-- The links others hold on the ticket and its own blockers, but for those with the survivor itself, save that it is a sub-ticket.
SELECT l.ticket_id, l.kind, l.target_id, EXISTS (SELECT 1 FROM ticket_links p WHERE p.kind = 'parent' AND p.ticket_id = sqlc.arg(into_id)) AS into_is_nested
FROM ticket_links l
WHERE (l.target_id = sqlc.arg(ticket_id) AND (l.ticket_id != sqlc.arg(into_id) OR l.kind = 'parent'))
   OR (l.ticket_id = sqlc.arg(ticket_id) AND l.kind = 'blocked_by' AND l.target_id != sqlc.arg(into_id))
ORDER BY l.created_at, l.ticket_id, l.kind, l.target_id;

-- name: TicketsShareProject :one
SELECT COUNT(*) FROM tickets a JOIN tickets b ON b.project_id IS a.project_id WHERE a.id = sqlc.arg(a) AND b.id = sqlc.arg(b);

-- name: RepointTicketLink :execrows
-- OR IGNORE: a link the survivor already holds stays where it was.
UPDATE OR IGNORE ticket_links SET ticket_id = sqlc.arg(new_ticket_id), target_id = sqlc.arg(new_target_id)
WHERE ticket_id = sqlc.arg(ticket_id) AND kind = sqlc.arg(kind) AND target_id = sqlc.arg(target_id);

-- name: MoveCrashTickets :many
UPDATE stack_crash_tickets SET ticket_id = sqlc.arg(to_id) WHERE ticket_id = sqlc.arg(from_id) RETURNING stack_id, subject;

-- name: MoveCrashTicketBack :exec
-- Only a tie still on the survivor goes back; one re-tied to a newer ticket since stays there.
UPDATE stack_crash_tickets SET ticket_id = sqlc.arg(to_id) WHERE stack_id = sqlc.arg(stack_id) AND subject = sqlc.arg(subject) AND ticket_id = sqlc.arg(from_id);

-- name: MoveErrorGroups :many
UPDATE error_groups SET ticket_id = sqlc.arg(to_id) WHERE ticket_id = sqlc.arg(from_id) RETURNING id;

-- name: MoveErrorGroupsBack :exec
UPDATE error_groups SET ticket_id = sqlc.arg(to_id) WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND ticket_id = sqlc.arg(from_id);

-- name: GetTicketMergeFields :one
SELECT status, category_id, position, priority, doc_id, reporter_kind, reporter_login, reporter_automation_id, reporter_automation_name, reporter_source
FROM tickets WHERE id = ?;

-- name: SetMergedTicketFields :exec
UPDATE tickets SET revision = revision + 1, priority = ?, doc_id = ?, reporter_kind = ?, reporter_login = ?, reporter_automation_id = ?,
  reporter_automation_name = ?, reporter_source = ?, updated_at = ? WHERE id = ?;

-- name: RestoreTicketPriority :execrows
-- Only a value nobody changed since the merge goes back.
UPDATE tickets SET revision = revision + 1, priority = sqlc.arg(old) WHERE id = sqlc.arg(id) AND priority = sqlc.arg(new);

-- name: RestoreTicketDoc :execrows
UPDATE tickets SET revision = revision + 1, doc_id = sqlc.arg(new_doc_id) WHERE id = sqlc.arg(id) AND doc_id = sqlc.arg(doc_id);

-- name: RestoreTicketReporter :exec
UPDATE tickets SET revision = revision + 1, reporter_kind = ?, reporter_login = ?, reporter_automation_id = ?, reporter_automation_name = ?, reporter_source = ?
WHERE id = ? AND reporter_kind = 'email';

-- name: RestoreTicketStatus :exec
UPDATE tickets SET revision = revision + 1, status = sqlc.arg(old), position = sqlc.arg(position), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status = sqlc.arg(new);

-- name: DeleteTicketPRLinkRow :exec
DELETE FROM ticket_pr_links WHERE ticket_id = ? AND pr_owner = ? AND pr_repo = ? AND pr_number = ?;

-- name: DeleteTicketBranchLinkRow :exec
DELETE FROM ticket_branch_links WHERE ticket_id = ? AND branch_owner = ? AND branch_repo = ? AND branch_name = ?;

-- name: ListOtherMergesInto :many
-- The duplicates merged into the survivor after ticket_id (or in the same second) and still there, the earliest first: what
-- one merged before it brought was there already, or a person has taken it off. Each with what it has of its own that a merge shares out; labels and people, those of its thread, are JSON arrays.
SELECT m.ticket_id, m.moved, t.priority, t.doc_id, t.reporter_kind = 'email' AS mailed,
       t.reporter_kind, t.reporter_login, t.reporter_automation_id, t.reporter_automation_name, t.reporter_source,
       CAST(COALESCE((SELECT r.release_id FROM release_tickets r WHERE r.ticket_id = t.id), '') AS TEXT) AS release_id,
       CAST((SELECT json_group_array(l.label) FROM ticket_labels l WHERE l.ticket_id = t.id) AS TEXT) AS labels,
       CAST((SELECT json_group_array(p.user_id) FROM conversation_participants p JOIN conversations c ON c.id = p.conversation_id
             WHERE c.ticket_id = t.id) AS TEXT) AS people
FROM ticket_merges m JOIN tickets t ON t.id = m.ticket_id
WHERE m.into_id = sqlc.arg(into_id) AND m.state = 'merged' AND m.ticket_id != sqlc.arg(ticket_id)
  AND m.merged_at >= (SELECT l.merged_at FROM ticket_merges l WHERE l.ticket_id = sqlc.arg(ticket_id))
ORDER BY m.merged_at, m.ticket_id;

-- name: SettleTicketMerges :exec
-- A person changed what on the survivor, so no merge into it so far has a say in that value any more.
UPDATE ticket_merges SET moved = json_insert(moved, '$.settled[#]', CAST(sqlc.arg(what) AS TEXT))
WHERE into_id = sqlc.arg(into_id) AND state = 'merged'
  AND NOT EXISTS (SELECT 1 FROM json_each(ticket_merges.moved, '$.settled') s WHERE s.value = CAST(sqlc.arg(what) AS TEXT));

-- name: ListMergesNaming :many
-- The merge records that may name something, by its name in their JSON.
SELECT ticket_id, moved FROM ticket_merges WHERE state = 'merged' AND instr(lower(moved), lower(sqlc.arg(name))) > 0;

-- name: ListPRLinksOfRepo :many
SELECT * FROM ticket_pr_links WHERE lower(pr_owner) = lower(sqlc.arg(owner)) AND lower(pr_repo) = lower(sqlc.arg(repo));

-- name: ListBranchLinksOfRepo :many
SELECT * FROM ticket_branch_links WHERE lower(branch_owner) = lower(sqlc.arg(owner)) AND lower(branch_repo) = lower(sqlc.arg(repo));

-- name: SetTicketMergeMoved :exec
UPDATE ticket_merges SET moved = ? WHERE ticket_id = ?;

-- name: StatusInProject :one
SELECT COUNT(*) FROM statuses WHERE id = ? AND project_id = ?;

-- name: FirstBacklogStatus :one
-- Where an un-merged ticket goes when the column it left is gone: the first backlog column, else the first column.
SELECT id FROM statuses WHERE project_id = ? ORDER BY kind != 'backlog', position, id LIMIT 1;

-- name: DeleteTicketReleaseIf :execrows
DELETE FROM release_tickets WHERE ticket_id = ? AND release_id = ?;
