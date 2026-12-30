-- name: CreateConversation :exec
INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, doc_id, project_id, stack_id, parent_message_id, created_by, created_at, updated_at, is_general, private) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ThreadWorkspace :one
-- The workspace of the ticket, doc or project a thread is about; empty for a conversation about none of them.
SELECT CAST(COALESCE(
    (SELECT p.workspace_id FROM tickets t JOIN projects p ON p.id = t.project_id WHERE t.id = sqlc.arg(ticket_id)),
    (SELECT p.workspace_id FROM docs d JOIN projects p ON p.id = d.project_id WHERE d.id = sqlc.arg(doc_id)),
    (SELECT p.workspace_id FROM projects p WHERE p.id = sqlc.arg(project_id)), '') AS TEXT) AS workspace_id;

-- name: MoveTicketThread :exec
UPDATE conversations SET workspace_id = (SELECT p.workspace_id FROM projects p WHERE p.id = sqlc.arg(project_id))
WHERE kind = 'ticket_thread' AND ticket_id = sqlc.arg(ticket_id);

-- name: RenameConversation :execrows
UPDATE conversations SET name = ?, updated_at = ? WHERE id = ?;

-- name: DeleteConversation :execrows
DELETE FROM conversations WHERE id = ?;

-- name: SetConversationPrivate :execrows
UPDATE conversations SET private = ?, updated_at = ? WHERE id = ?;

-- name: DeleteConversationParticipants :exec
DELETE FROM conversation_participants WHERE conversation_id = ?;

-- name: DeleteConversationParticipant :exec
DELETE FROM conversation_participants WHERE conversation_id = ? AND user_id = ?;

-- name: InsertConversationParticipant :exec
INSERT INTO conversation_participants (conversation_id, user_id, created_at) VALUES (?, ?, ?)
    ON CONFLICT(conversation_id, user_id) DO NOTHING;

-- name: GetConversation :one
SELECT * FROM conversations WHERE id = ?;

-- name: GetTicketThread :one
SELECT * FROM conversations WHERE ticket_id = ?;

-- name: GetDocThread :one
SELECT * FROM conversations WHERE doc_id = ?;

-- name: GetInterviewThread :one
SELECT * FROM conversations WHERE project_id = ? AND kind = 'interview_thread';

-- name: GetStackThread :one
SELECT * FROM conversations WHERE stack_id = ?;

-- name: ListTicketIDsWithThreads :many
SELECT ticket_id FROM conversations WHERE ticket_id IN (sqlc.slice('ids'));

-- name: ListTicketIDsWithThreadsInProject :many
SELECT c.ticket_id FROM tickets t JOIN conversations c ON c.ticket_id = t.id WHERE t.project_id = ?;

-- name: ListConversationsForUser :many
-- every_kind lists all of them; otherwise only kinds, so a client that shows channels never reads the ticket threads.
-- Found from the person's own ones: a workspace holds a thread per ticket, and most are not theirs.
WITH listed AS (
    SELECT c.id FROM conversations c
    WHERE c.workspace_id = sqlc.arg(workspace_id) AND c.kind IN ('channel', 'voice_channel', 'doc_thread')
    UNION
    SELECT c.id FROM conversation_participants p
    JOIN conversations c ON c.id = p.conversation_id
    WHERE p.user_id = sqlc.arg(user_id) AND (c.workspace_id = sqlc.arg(workspace_id) OR c.kind = 'dm' AND NOT EXISTS (
        SELECT 1 FROM conversation_participants o
        WHERE o.conversation_id = c.id AND NOT EXISTS (
            SELECT 1 FROM workspace_members w WHERE w.user_id = o.user_id AND w.workspace_id = sqlc.arg(workspace_id))))
)
SELECT sqlc.embed(c), COALESCE(d.title, '') AS doc_title, COALESCE(t.project_id, '') AS ticket_project, COALESCE(t.title, '') AS ticket_title,
       COALESCE(p.prefix, '') AS ticket_prefix, COALESCE(t.number, 0) AS ticket_number
FROM conversations c JOIN listed l ON l.id = c.id
LEFT JOIN docs d ON d.id = c.doc_id AND d.deleted_at IS NULL
LEFT JOIN tickets t ON t.id = c.ticket_id
LEFT JOIN projects p ON p.id = t.project_id
WHERE sqlc.arg(every_kind) OR c.kind IN (SELECT value FROM json_each(sqlc.arg(kinds)))
ORDER BY c.created_at;

-- name: ListChannelsInWorkspace :many
SELECT * FROM conversations WHERE workspace_id = ? AND kind = 'channel' ORDER BY created_at;

-- name: ListMemberConversationsForUser :many
-- ListConversationsForUser without doc and ticket threads, which a paged list decides by access in SQL (ADR 0140).
WITH listed AS (
    SELECT c.id FROM conversations c
    WHERE c.workspace_id = sqlc.arg(workspace_id) AND c.kind IN ('channel', 'voice_channel')
    UNION
    SELECT c.id FROM conversation_participants p
    JOIN conversations c ON c.id = p.conversation_id
    WHERE p.user_id = sqlc.arg(user_id) AND c.kind NOT IN ('doc_thread', 'ticket_thread')
      AND (c.workspace_id = sqlc.arg(workspace_id) OR c.kind = 'dm' AND NOT EXISTS (
        SELECT 1 FROM conversation_participants o
        WHERE o.conversation_id = c.id AND NOT EXISTS (
            SELECT 1 FROM workspace_members w WHERE w.user_id = o.user_id AND w.workspace_id = sqlc.arg(workspace_id))))
)
SELECT sqlc.embed(c) FROM conversations c JOIN listed l ON l.id = c.id;

-- name: ListConversationsByIDs :many
SELECT sqlc.embed(c), COALESCE(d.title, '') AS doc_title, COALESCE(t.title, '') AS ticket_title, COALESCE(p.prefix, '') AS ticket_prefix,
       COALESCE(t.number, 0) AS ticket_number
FROM conversations c
LEFT JOIN docs d ON d.id = c.doc_id AND d.deleted_at IS NULL
LEFT JOIN tickets t ON t.id = c.ticket_id
LEFT JOIN projects p ON p.id = t.project_id
WHERE c.id IN (sqlc.slice('ids'));

-- name: ListLastMessages :many
-- One step back on idx_messages_conversation per conversation, the newest as ListLiveMessagesNewestFirst orders them; a preview needs no more of a long body.
SELECT m.conversation_id, m.author_id, m.author_kind, m.author_name, m.created_at, CAST(substr(m.body, 1, 4000) AS TEXT) AS body
FROM json_each(sqlc.arg(conversations)) AS asked
CROSS JOIN messages AS m ON m.rowid = (
    SELECT l.rowid FROM messages AS l WHERE l.conversation_id = asked.value AND l.deleted_at IS NULL ORDER BY l.created_at DESC, l.rowid DESC LIMIT 1);

-- name: ListParticipantsByConversationIDs :many
SELECT conversation_id, user_id FROM conversation_participants WHERE conversation_id IN (sqlc.slice('ids'));

-- name: CreateMessage :exec
INSERT INTO messages (id, conversation_id, author_id, author_kind, author_name, author_avatar_url, body, mentions, attachment_id, handoffs, embeds, via, anchor, diff_line, reply_to, ask_target_id, ask_status, edited_at, deleted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?);

-- name: SetAgentThread :execrows
UPDATE conversations SET agent_thread_id = ? WHERE id = ?;

-- name: SetAgentSyncedAt :execrows
-- Never back: of two turns that start together, the one that read less may be noted last.
UPDATE conversations SET agent_synced_at = MAX(agent_synced_at, CAST(sqlc.arg(at) AS INTEGER)) WHERE id = sqlc.arg(id);

-- name: RecordAgentPrompt :exec
-- Notes the last of the messages a prompt held, by commit order; receipts is the conversation's own prefix of event_id.
INSERT OR IGNORE INTO processed_events (event_id, processed_at)
SELECT CAST(sqlc.arg(receipts) AS TEXT) || m.id, sqlc.arg(kept_until) FROM messages AS m
WHERE m.id IN (SELECT value FROM json_each(sqlc.arg(held))) ORDER BY m.rowid DESC LIMIT 1;

-- name: DropOlderAgentPrompts :exec
DELETE FROM processed_events WHERE processed_events.event_id > sqlc.arg(receipts) AND processed_events.event_id < sqlc.arg(receipts_end)
  AND processed_events.event_id <> (SELECT p.event_id FROM processed_events AS p JOIN messages AS m ON m.id = substr(p.event_id, length(CAST(sqlc.arg(receipts) AS TEXT)) + 1)
    WHERE p.event_id > sqlc.arg(receipts) AND p.event_id < sqlc.arg(receipts_end) ORDER BY m.rowid DESC LIMIT 1);

-- name: SetAgentSeen :execrows
UPDATE conversations SET agent_seen = ? WHERE id = ?;

-- name: ListConversationsWithOpenAgentTurns :many
-- The agent keeps its open turns beside the marker as JSON; a marker alone is a plain id.
SELECT id FROM conversations WHERE agent_seen LIKE '{%' ORDER BY id;

-- name: GetConversationByAgentThread :one
SELECT * FROM conversations WHERE agent_thread_id = ? AND agent_thread_id != ''
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = conversations.workspace_id AND w.archived_at IS NOT NULL)
LIMIT 1;

-- name: GetMessage :one
SELECT * FROM messages WHERE id = ?;

-- name: IsNoteOpen :one
-- Asked before every keystroke of a note's live text, so it reads neither the message nor its reactions.
SELECT CAST(deleted_at IS NULL AND attachment_id IS NOT NULL AND attachment_id <> '' AS INTEGER) AS open FROM messages WHERE id = ?;

-- name: ListMessages :many
-- Times keep whole seconds and a relayed message's id comes from its key, so rowid, the order rows were written, breaks a tie.
SELECT * FROM messages WHERE conversation_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?;

-- name: ListLiveMessagesNewestFirst :many
SELECT * FROM messages WHERE conversation_id = ? AND deleted_at IS NULL ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?;

-- name: CountLiveMessages :one
SELECT COUNT(*) FROM messages WHERE conversation_id = ? AND deleted_at IS NULL;

-- name: ListNotes :many
SELECT * FROM messages WHERE conversation_id = ? AND author_kind = 'agent' AND attachment_id IS NOT NULL AND deleted_at IS NULL
ORDER BY created_at DESC, rowid DESC;

-- name: ChatQuestionAsker :one
-- The person an Agent question card was posted for, read from the card whose body carries the request id (ADR 0273);
-- idx_messages_conversation holds the scan to the one conversation.
SELECT author_id FROM messages
WHERE conversation_id = sqlc.arg(conversation_id) AND author_kind = 'agent' AND deleted_at IS NULL
  AND body LIKE '```nexul-question%' AND instr(body, '"request_id":' || json_quote(CAST(sqlc.arg(request_id) AS TEXT))) > 0
ORDER BY created_at DESC LIMIT 1;

-- name: ListMessagesSince :many
-- A message is stored to the second and may commit after a later one, so what committed after the last prompt's newest
-- message is new too; with no receipt yet, only what is strictly later is. The day keeps the read off the whole conversation.
SELECT h.* FROM messages AS h WHERE h.conversation_id = sqlc.arg(conversation_id) AND h.deleted_at IS NULL
  AND h.created_at > sqlc.arg(since) - 86400 AND (h.created_at > sqlc.arg(since) OR h.rowid > (SELECT m.rowid FROM processed_events AS p JOIN messages AS m ON m.id = substr(p.event_id, length(CAST(sqlc.arg(receipts) AS TEXT)) + 1)
    WHERE p.event_id > sqlc.arg(receipts) AND p.event_id < sqlc.arg(receipts_end)))
ORDER BY h.created_at, h.rowid;

-- name: UpdateMessage :execrows
-- A deleted message takes no edit, so one sent beside its delete never writes the text back.
UPDATE messages SET body = ?, mentions = ?, edited_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;

-- name: SetMessageResolved :execrows
UPDATE messages SET resolved_at = ?, resolved_by = ?, updated_at = ? WHERE id = ? AND anchor IS NOT NULL AND deleted_at IS NULL;

-- name: ListDocComments :many
-- A doc's comments and the replies under live ones, oldest first; open_only keeps the unresolved comments and their replies.
SELECT m.* FROM messages m
LEFT JOIN messages root ON root.id = m.reply_to
WHERE m.conversation_id = sqlc.arg(conversation_id) AND m.deleted_at IS NULL
  AND (m.anchor IS NOT NULL OR (root.anchor IS NOT NULL AND root.deleted_at IS NULL))
  AND (NOT sqlc.arg(open_only) OR (m.anchor IS NOT NULL AND m.resolved_at IS NULL) OR (m.reply_to IS NOT NULL AND root.resolved_at IS NULL))
ORDER BY m.created_at, m.rowid LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: ListLineComments :many
-- The newest live comments on a diff's lines, which the caller turns oldest first.
SELECT * FROM messages WHERE conversation_id = ? AND diff_line IS NOT NULL AND deleted_at IS NULL ORDER BY created_at DESC, rowid DESC LIMIT ?;

-- name: CountDocComments :one
SELECT COUNT(*) FROM messages m
LEFT JOIN messages root ON root.id = m.reply_to
WHERE m.conversation_id = sqlc.arg(conversation_id) AND m.deleted_at IS NULL
  AND (m.anchor IS NOT NULL OR (root.anchor IS NOT NULL AND root.deleted_at IS NULL))
  AND (NOT sqlc.arg(open_only) OR (m.anchor IS NOT NULL AND m.resolved_at IS NULL) OR (m.reply_to IS NOT NULL AND root.resolved_at IS NULL));

-- name: SetMessageTicket :execrows
UPDATE messages SET ticket_id = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL AND ticket_id IS NULL;

-- name: DeleteMessage :execrows
UPDATE messages SET body = '', mentions = '[]', attachment_id = NULL, handoffs = NULL, embeds = NULL, deleted_at = ?, updated_at = ? WHERE id = ?;

-- name: ListNoteFiles :many
SELECT id, name, data FROM attachments WHERE id IN (sqlc.slice('ids'));

-- name: TouchNoteMessage :execrows
UPDATE messages SET updated_at = ? WHERE id = ? AND attachment_id = ? AND deleted_at IS NULL;

-- name: ReplaceNoteFileData :execrows
UPDATE attachments SET data = ?, size = ? WHERE id = ?;

-- name: DeleteNoteImages :exec
-- Only images the note's author or whoever deletes it uploaded, as only an uploader deletes a file, and that nothing left
-- in the thread shows: no message, no other note, not the ticket's description. Runs after the note itself is deleted.
DELETE FROM attachments WHERE attachments.conversation_id = sqlc.arg(conversation_id) AND attachments.content_type LIKE 'image/%'
  AND attachments.uploaded_by IN (sqlc.arg(author_id), sqlc.arg(deleter_id))
  AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = attachments.conversation_id AND m.deleted_at IS NULL
    AND instr(m.body, '/api/attachments/' || attachments.id) > 0)
  AND NOT EXISTS (SELECT 1 FROM messages m JOIN attachments n ON n.id = m.attachment_id
    WHERE m.conversation_id = attachments.conversation_id AND m.deleted_at IS NULL
    AND instr(CAST(n.data AS TEXT), '/api/attachments/' || attachments.id) > 0)
  AND NOT EXISTS (SELECT 1 FROM conversations c JOIN tickets t ON t.id = c.ticket_id WHERE c.id = attachments.conversation_id
    AND instr(t.body, '/api/attachments/' || attachments.id) > 0)
  AND attachments.id IN (sqlc.slice('ids'));

-- name: IsNoteFile :one
SELECT EXISTS (SELECT 1 FROM messages WHERE conversation_id = ? AND attachment_id = ?);

-- name: MarkRead :exec
INSERT INTO conversation_unread_state (user_id, conversation_id, last_read_at) VALUES (?, ?, ?)
    ON CONFLICT(user_id, conversation_id) DO UPDATE SET last_read_at = excluded.last_read_at;

-- name: UnreadCounts :many
-- Of the conversations ListConversationsForUser lists.
WITH listed AS (
    SELECT c.id FROM conversations c
    WHERE c.workspace_id = sqlc.arg(workspace_id) AND c.kind IN ('channel', 'voice_channel', 'doc_thread')
    UNION
    SELECT c.id FROM conversation_participants p
    JOIN conversations c ON c.id = p.conversation_id
    WHERE p.user_id = sqlc.arg(user_id) AND (c.workspace_id = sqlc.arg(workspace_id) OR c.kind = 'dm' AND NOT EXISTS (
        SELECT 1 FROM conversation_participants o
        WHERE o.conversation_id = c.id AND NOT EXISTS (
            SELECT 1 FROM workspace_members w WHERE w.user_id = o.user_id AND w.workspace_id = sqlc.arg(workspace_id))))
)
SELECT sqlc.embed(c), COALESCE(t.project_id, '') AS ticket_project, n.count FROM (
    SELECT l.id, COUNT(*) AS count FROM listed l
    LEFT JOIN conversation_unread_state u ON u.conversation_id = l.id AND u.user_id = sqlc.arg(user_id)
    JOIN messages m ON m.conversation_id = l.id AND m.deleted_at IS NULL AND m.author_id != sqlc.arg(user_id) AND m.created_at > COALESCE(u.last_read_at, 0)
    GROUP BY l.id
) n JOIN conversations c ON c.id = n.id
LEFT JOIN tickets t ON t.id = c.ticket_id;

-- name: InsertMessageReaction :execrows
INSERT INTO message_reactions (message_id, emoji, user_id, created_at) VALUES (?, ?, ?, ?)
    ON CONFLICT(message_id, emoji, user_id) DO NOTHING;

-- name: DeleteMessageReaction :execrows
DELETE FROM message_reactions WHERE message_id = ? AND emoji = ? AND user_id = ?;

-- name: ListMessageReactions :many
SELECT message_id, emoji, user_id FROM message_reactions WHERE message_id IN (sqlc.slice('ids')) ORDER BY created_at, rowid;

-- name: DecideAsk :execrows
UPDATE messages SET ask_status = @to_status, ask_decided_at = @decided_at, updated_at = @decided_at
WHERE id = @id AND ask_status = 'asked' AND deleted_at IS NULL;

-- name: FailAsk :execrows
UPDATE messages SET ask_status = 'failed', updated_at = @at
WHERE id = @id AND ask_status = 'accepted' AND deleted_at IS NULL;

-- name: ListAcceptedAsks :many
SELECT id FROM messages WHERE ask_status = 'accepted' AND deleted_at IS NULL ORDER BY ask_decided_at;

-- name: ReplyToAsk :one
UPDATE messages SET ask_status = 'replied', ask_reply_id = @reply_id, updated_at = @at
WHERE id = @ask_id AND conversation_id = @conversation_id AND ask_target_id = @target_id
  AND ask_status = 'accepted' AND deleted_at IS NULL
RETURNING id;

-- name: CountOpenAsksBetween :one
SELECT COUNT(*) FROM messages WHERE conversation_id = @conversation_id AND deleted_at IS NULL
  AND ((author_id = @a AND ask_target_id = @b) OR (author_id = @b AND ask_target_id = @a))
  AND ((ask_status = 'asked' AND created_at > @fresh) OR (ask_status = 'accepted' AND ask_decided_at > @fresh));

-- name: CountAsksBetweenSince :one
SELECT COUNT(*) FROM messages WHERE ask_status IS NOT NULL AND created_at >= @since
  AND ((author_id = @a AND ask_target_id = @b) OR (author_id = @b AND ask_target_id = @a));

-- name: AsksFromSince :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(created_at), 0) AS INTEGER) AS oldest FROM messages
WHERE ask_status IS NOT NULL AND author_id = @author_id AND ask_target_id = @target_id AND created_at > @since;
