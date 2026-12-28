package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ chat.Repo = (*ChatRepo)(nil)

type ChatRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
	// stream decides whether a bot post's audit row is queued for the audit stream.
	stream *auditStream
}

// CreateConversation trips a unique index on a duplicate channel name or ticket thread.
func (r *ChatRepo) CreateConversation(ctx context.Context, c *chat.Conversation, participantIDs []string, evts ...chat.ConversationEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Read inside the write, so a ticket moving meanwhile cannot leave its new thread in the workspace it left.
		home, err := q.ThreadWorkspace(ctx, sqlcgen.ThreadWorkspaceParams{TicketID: c.TicketID, DocID: c.DocID, ProjectID: c.ProjectID})
		if err != nil {
			return fmt.Errorf("workspace of conversation %s: %w", c.ID, err)
		}
		c.WorkspaceID = cmp.Or(home, c.WorkspaceID)
		err = q.CreateConversation(ctx, sqlcgen.CreateConversationParams{
			ID: c.ID, WorkspaceID: c.WorkspaceID, Kind: string(c.Kind), Name: c.Name,
			TicketID:        sql.NullString{String: c.TicketID, Valid: c.TicketID != ""},
			DocID:           sql.NullString{String: c.DocID, Valid: c.DocID != ""},
			ProjectID:       sql.NullString{String: c.ProjectID, Valid: c.ProjectID != ""},
			StackID:         sql.NullString{String: c.StackID, Valid: c.StackID != ""},
			ParentMessageID: c.ParentMessageID, CreatedBy: c.CreatedBy,
			CreatedAt: c.CreatedAt.Unix(), UpdatedAt: c.UpdatedAt.Unix(), IsGeneral: boolToInt(c.General), Private: boolToInt(c.Private),
		})
		if err != nil {
			return fmt.Errorf("insert conversation %s: %w", c.ID, classifyWriteErr(err))
		}
		if err := insertParticipants(ctx, q, c.ID, participantIDs, c.CreatedAt); err != nil {
			return err
		}
		built := make([]eventbus.OutboxEvent, len(evts))
		for i, evt := range evts {
			built[i] = evt(*c)
		}
		return enqueueChatOutbox(ctx, tx, built)
	})
}

func insertParticipants(ctx context.Context, q *sqlcgen.Queries, conversationID string, userIDs []string, at time.Time) error {
	for _, uid := range userIDs {
		if err := q.InsertConversationParticipant(ctx, sqlcgen.InsertConversationParticipantParams{
			ConversationID: conversationID, UserID: uid, CreatedAt: at.Unix(),
		}); err != nil {
			return fmt.Errorf("add participant %s to conversation %s: %w", uid, conversationID, classifyWriteErr(err))
		}
	}
	return nil
}

// SetChannelPrivate drops every participant row first, so a public channel's leftover creator row never makes a member.
func (r *ChatRepo) SetChannelPrivate(ctx context.Context, id string, private bool, memberIDs []string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.SetConversationPrivate(ctx, sqlcgen.SetConversationPrivateParams{Private: boolToInt(private), UpdatedAt: at.Unix(), ID: id})
		if err != nil {
			return fmt.Errorf("set conversation %s private: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("set conversation %s private: %w", id, apperrs.ErrNotFound)
		}
		if err := q.DeleteConversationParticipants(ctx, id); err != nil {
			return fmt.Errorf("clear participants of conversation %s: %w", id, err)
		}
		if err := insertParticipants(ctx, q, id, memberIDs, at); err != nil {
			return err
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) AddParticipants(ctx context.Context, id string, userIDs []string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := insertParticipants(ctx, r.q.WithTx(tx), id, userIDs, at); err != nil {
			return err
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) RemoveParticipants(ctx context.Context, id string, userIDs []string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, uid := range userIDs {
			if err := q.DeleteConversationParticipant(ctx, sqlcgen.DeleteConversationParticipantParams{ConversationID: id, UserID: uid}); err != nil {
				return fmt.Errorf("remove participant %s from conversation %s: %w", uid, id, err)
			}
		}
		// Two members who leave at the same moment each read the other as staying.
		left, err := q.ListParticipantsByConversationIDs(ctx, []string{id})
		if err != nil {
			return fmt.Errorf("list who stays in conversation %s: %w", id, err)
		}
		if len(left) > 0 {
			return enqueueChatOutbox(ctx, tx, evts)
		}
		c, err := q.GetConversation(ctx, id)
		if err != nil {
			return fmt.Errorf("get conversation %s: %w", id, notFoundIfNoRows(err))
		}
		if c.Private != 0 {
			return chat.LastMemberStays(c.Name)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) GetConversation(ctx context.Context, id string) (*chat.Conversation, error) {
	row, err := r.q.GetConversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get conversation %s: %w", id, notFoundIfNoRows(err))
	}
	c := toConversation(row)
	if err := r.attachParticipants(ctx, []*chat.Conversation{c}); err != nil {
		return nil, fmt.Errorf("attach participants: %w", err)
	}
	return c, nil
}

// RenameConversation trips the channel-name unique index on a duplicate, the same conflict create reports.
func (r *ChatRepo) RenameConversation(ctx context.Context, id, name string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RenameConversation(ctx, sqlcgen.RenameConversationParams{Name: name, UpdatedAt: at.Unix(), ID: id})
		if err != nil {
			return fmt.Errorf("rename conversation %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("rename conversation %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// DeleteConversation relies on ON DELETE CASCADE for messages, participants, read state, attachments, and bots; a rule
// names its channel with no foreign key, so it goes here.
func (r *ChatRepo) DeleteConversation(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DeleteConversation(ctx, id)
		if err := affectedOne(n, err, "delete conversation %s", id); err != nil {
			return err
		}
		if err := q.DeleteOverwritesByResource(ctx, sqlcgen.DeleteOverwritesByResourceParams{ResourceType: "channel", ResourceID: id}); err != nil {
			return fmt.Errorf("delete the rules of channel %s: %w", id, err)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) GetChannelByName(ctx context.Context, workspaceID, name string) (*chat.Conversation, error) {
	row, err := r.q.GetChannelByName(ctx, sqlcgen.GetChannelByNameParams{WorkspaceID: workspaceID, Name: name})
	if err != nil {
		return nil, fmt.Errorf("get channel %q in workspace %s: %w", name, workspaceID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

func (r *ChatRepo) GetTicketThread(ctx context.Context, ticketID string) (*chat.Conversation, error) {
	row, err := r.q.GetTicketThread(ctx, nullString(ticketID))
	if err != nil {
		return nil, fmt.Errorf("get ticket thread for ticket %s: %w", ticketID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

func (r *ChatRepo) GetDocThread(ctx context.Context, docID string) (*chat.Conversation, error) {
	row, err := r.q.GetDocThread(ctx, nullString(docID))
	if err != nil {
		return nil, fmt.Errorf("get doc thread for doc %s: %w", docID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

func (r *ChatRepo) GetInterviewThread(ctx context.Context, projectID string) (*chat.Conversation, error) {
	row, err := r.q.GetInterviewThread(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("get interview thread for project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

func (r *ChatRepo) GetStackThread(ctx context.Context, stackID string) (*chat.Conversation, error) {
	row, err := r.q.GetStackThread(ctx, nullString(stackID))
	if err != nil {
		return nil, fmt.Errorf("get stack thread for stack %s: %w", stackID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

// HasTicketThreads batches the thread-exists check for the board's card indicator; ids with no thread are absent.
func (r *ChatRepo) HasTicketThreads(ctx context.Context, ticketIDs []string) (map[string]bool, error) {
	if len(ticketIDs) == 0 {
		return map[string]bool{}, nil
	}
	ids := make([]sql.NullString, len(ticketIDs))
	for i, id := range ticketIDs {
		ids[i] = nullString(id)
	}
	rows, err := r.q.ListTicketIDsWithThreads(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("has ticket threads: %w", err)
	}
	return markThreads(rows), nil
}

func (r *ChatRepo) TicketThreadsIn(ctx context.Context, projectID string) (map[string]bool, error) {
	rows, err := r.q.ListTicketIDsWithThreadsInProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("ticket threads: %w", err)
	}
	return markThreads(rows), nil
}

func markThreads(ticketIDs []sql.NullString) map[string]bool {
	out := make(map[string]bool, len(ticketIDs))
	for _, id := range ticketIDs {
		out[id.String] = true
	}
	return out
}

// ListConversationsForUser returns every public channel plus every conversation the user has a participant row in, of
// kinds alone when any are named.
func (r *ChatRepo) ListConversationsForUser(ctx context.Context, workspaceID, userID string, kinds ...chat.Kind) ([]*chat.Conversation, error) {
	rows, err := r.q.ListConversationsForUser(ctx, sqlcgen.ListConversationsForUserParams{UserID: userID, WorkspaceID: workspaceID, EveryKind: len(kinds) == 0, Kinds: kindsJSON(kinds)})
	if err != nil {
		return nil, fmt.Errorf("list conversations for user %s: %w", userID, err)
	}
	out := make([]*chat.Conversation, 0, len(rows))
	for _, row := range rows {
		c := toConversation(row.Conversation)
		c.DocTitle, c.TicketProjectID = row.DocTitle, row.TicketProject
		out = append(out, c)
	}
	if err := r.attachParticipants(ctx, out); err != nil {
		return nil, fmt.Errorf("attach participants: %w", err)
	}
	return out, nil
}

// ListChannels reads every text channel of a workspace, private ones included, with who is in each.
func (r *ChatRepo) ListChannels(ctx context.Context, workspaceID string) ([]*chat.Conversation, error) {
	rows, err := r.q.ListChannelsInWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list channels of workspace %s: %w", workspaceID, err)
	}
	out := make([]*chat.Conversation, 0, len(rows))
	for _, row := range rows {
		out = append(out, toConversation(row))
	}
	if err := r.attachParticipants(ctx, out); err != nil {
		return nil, fmt.Errorf("attach participants: %w", err)
	}
	return out, nil
}

// ListMemberConversationsForUser is ListConversationsForUser without its doc and ticket threads.
func (r *ChatRepo) ListMemberConversationsForUser(ctx context.Context, workspaceID, userID string) ([]*chat.Conversation, error) {
	rows, err := r.q.ListMemberConversationsForUser(ctx, sqlcgen.ListMemberConversationsForUserParams{UserID: userID, WorkspaceID: workspaceID})
	if err != nil {
		return nil, fmt.Errorf("list member conversations for user %s: %w", userID, err)
	}
	out := make([]*chat.Conversation, 0, len(rows))
	for _, row := range rows {
		out = append(out, toConversation(row.Conversation))
	}
	if err := r.attachParticipants(ctx, out); err != nil {
		return nil, fmt.Errorf("attach participants: %w", err)
	}
	return out, nil
}

// PageConversations reads one window of the conversations p lets through, oldest first, and how many there are.
func (r *ChatRepo) PageConversations(ctx context.Context, p chat.ConversationPage, w paging.Window) ([]*chat.Conversation, int, error) {
	branches, args := []string{"c.id IN (SELECT value FROM json_each(?))"}, []any{idsJSON(p.Checked)}
	if p.Docs != nil {
		read, readArgs := readClause(p.Docs)
		branches = append(branches, "(c.kind = 'doc_thread' AND c.workspace_id = ? AND EXISTS (SELECT 1 FROM docs d WHERE d.id = c.doc_id AND d.deleted_at IS NULL AND "+read+"))")
		args = append(append(args, p.WorkspaceID), readArgs...)
	}
	tickets := "c.kind = 'ticket_thread' AND c.workspace_id = ? AND EXISTS (SELECT 1 FROM conversation_participants cp WHERE cp.conversation_id = c.id AND cp.user_id = ?)"
	args = append(args, p.WorkspaceID, p.UserID)
	if !p.AllTickets {
		tickets += " AND EXISTS (SELECT 1 FROM tickets t WHERE t.id = c.ticket_id AND t.project_id IN (SELECT value FROM json_each(?)))"
		args = append(args, idsJSON(p.TicketProjects))
	}
	q := pageQuery{from: "conversations c", id: "c.id", order: "c.created_at, c.id"}
	q.where("("+strings.Join(append(branches, "("+tickets+")"), " OR ")+")", args...)
	if len(p.Kinds) > 0 {
		q.where("c.kind IN (SELECT value FROM json_each(?))", kindsJSON(p.Kinds))
	}
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page conversations for user %s: %w", p.UserID, err)
	}
	if len(ids) == 0 {
		return []*chat.Conversation{}, total, nil
	}
	rows, err := r.q.ListConversationsByIDs(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("page conversations for user %s: %w", p.UserID, err)
	}
	out := make([]*chat.Conversation, 0, len(rows))
	for _, row := range rows {
		c := toConversation(row.Conversation)
		c.DocTitle = row.DocTitle
		out = append(out, c)
	}
	if err := r.attachParticipants(ctx, out); err != nil {
		return nil, 0, fmt.Errorf("attach participants: %w", err)
	}
	return inOrder(ids, out, func(c *chat.Conversation) string { return c.ID }), total, nil
}

func kindsJSON(kinds []chat.Kind) string {
	names := make([]string, 0, len(kinds))
	for _, k := range kinds {
		names = append(names, string(k))
	}
	return idsJSON(names)
}

// attachParticipants batch-fills ParticipantIDs on every DM and private channel — one query for the page, not one per conversation.
func (r *ChatRepo) attachParticipants(ctx context.Context, cs []*chat.Conversation) error {
	byID := make(map[string]*chat.Conversation, len(cs))
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Kind != chat.KindDM && !c.Private {
			continue
		}
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.q.ListParticipantsByConversationIDs(ctx, ids)
	if err != nil {
		return fmt.Errorf("list participants: %w", err)
	}
	for _, row := range rows {
		if c, ok := byID[row.ConversationID]; ok {
			c.ParticipantIDs = append(c.ParticipantIDs, row.UserID)
		}
	}
	return nil
}

func (r *ChatRepo) CreateMessage(ctx context.Context, m *chat.Message, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := withinAskFloor(ctx, r.q.WithTx(tx), m); err != nil {
			return err
		}
		if err := insertMessage(ctx, r.q.WithTx(tx), m); err != nil {
			return err
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// CreateBotMessage counts the post first, so a bot deleted since its URL was checked writes nothing.
func (r *ChatRepo) CreateBotMessage(ctx context.Context, m *chat.Message, audit string, evts ...eventbus.OutboxEvent) error {
	stream := r.stream.queues(ctx)
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.CountBotwebhookPost(ctx, sqlcgen.CountBotwebhookPostParams{LastPostAt: sql.NullInt64{Int64: m.CreatedAt.Unix(), Valid: true}, ID: m.AuthorID})
		if err != nil {
			return fmt.Errorf("count post of bot %s: %w", m.AuthorID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("count post of bot %s: %w", m.AuthorID, apperrs.ErrNotFound)
		}
		if err := insertMessage(ctx, q, m); err != nil {
			return err
		}
		err = appendAudit(ctx, q, sqlcgen.AppendAuditParams{ID: ids.New(), ActorType: "bot", ActorID: m.AuthorID, Action: audit, CreatedAt: m.CreatedAt.Unix(), Via: nullStringOrNil("webhook")}, stream)
		if err != nil {
			return fmt.Errorf("audit post of bot %s: %w", m.AuthorID, err)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func insertMessage(ctx context.Context, q *sqlcgen.Queries, m *chat.Message) error {
	mentionsJSON, err := json.Marshal(m.Mentions)
	if err != nil {
		return fmt.Errorf("marshal mentions: %w", err)
	}
	authorKind := m.AuthorKind
	if authorKind == "" {
		authorKind = chat.AuthorUser
	}
	var handoffs sql.NullString
	if len(m.Handoffs) > 0 {
		raw, err := json.Marshal(m.Handoffs)
		if err != nil {
			return fmt.Errorf("marshal hand-offs: %w", err)
		}
		handoffs = sql.NullString{String: string(raw), Valid: true}
	}
	params := sqlcgen.CreateMessageParams{
		ID: m.ID, ConversationID: m.ConversationID, AuthorID: m.AuthorID, AuthorKind: string(authorKind),
		AuthorName: nullStringOrNil(m.AuthorName), AuthorAvatarUrl: nullStringOrNil(m.AuthorAvatarURL),
		Body: m.Body, Mentions: string(mentionsJSON), AttachmentID: nullStringOrNil(m.AttachmentID),
		Handoffs: handoffs, Embeds: nullStringOrNil(string(m.Embeds)), Via: m.Via, CreatedAt: m.CreatedAt.Unix(), UpdatedAt: m.UpdatedAt.Unix(),
		Anchor: nullStringOrNil(m.Anchor), ReplyTo: nullStringOrNil(m.ReplyTo),
	}
	if m.DiffLine != nil {
		raw, err := json.Marshal(m.DiffLine)
		if err != nil {
			return fmt.Errorf("marshal diff line: %w", err)
		}
		params.DiffLine = nullStringOrNil(string(raw))
	}
	if m.Ask != nil {
		params.AskTargetID, params.AskStatus = nullStringOrNil(m.Ask.TargetID), nullStringOrNil(string(m.Ask.Status))
	}
	err = q.CreateMessage(ctx, params)
	if err != nil {
		return fmt.Errorf("insert message %s: %w", m.ID, classifyWriteErr(err))
	}
	return nil
}

// noteContentType is fixed rather than sniffed: the server writes a note's file, and markdown is never served inline.
const noteContentType = "text/markdown; charset=utf-8"

// CreateNote inserts the file before the message, so the message never points at a file that is not there.
func (r *ChatRepo) CreateNote(ctx context.Context, m *chat.Message, file *chat.NoteFile, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.CreateAttachment(ctx, sqlcgen.CreateAttachmentParams{
			ID: file.ID, ConversationID: nullString(m.ConversationID), Name: file.Name, ContentType: noteContentType,
			Size: int64(len(file.Markdown)), UploadedBy: m.AuthorID, CreatedAt: m.CreatedAt.Unix(), Data: []byte(file.Markdown),
		})
		if err != nil {
			return fmt.Errorf("insert note file %s: %w", file.ID, classifyWriteErr(err))
		}
		if err := insertMessage(ctx, q, m); err != nil {
			return err
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) ListNoteFiles(ctx context.Context, attachmentIDs []string) ([]*chat.NoteFile, error) {
	if len(attachmentIDs) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListNoteFiles(ctx, attachmentIDs)
	if err != nil {
		return nil, fmt.Errorf("list note files: %w", err)
	}
	out := make([]*chat.NoteFile, 0, len(rows))
	for _, row := range rows {
		out = append(out, &chat.NoteFile{ID: row.ID, Name: row.Name, Markdown: string(row.Data)})
	}
	return out, nil
}

// ReplaceNoteFile touches the message first, so a note deleted meanwhile refuses the write instead of reviving its file.
func (r *ChatRepo) ReplaceNoteFile(ctx context.Context, m *chat.Message, markdown string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.TouchNoteMessage(ctx, sqlcgen.TouchNoteMessageParams{UpdatedAt: at.Unix(), ID: m.ID, AttachmentID: nullString(m.AttachmentID)})
		if err != nil {
			return fmt.Errorf("touch note %s: %w", m.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("replace note %s: %w", m.ID, apperrs.ErrNotFound)
		}
		n, err = q.ReplaceNoteFileData(ctx, sqlcgen.ReplaceNoteFileDataParams{Data: []byte(markdown), Size: int64(len(markdown)), ID: m.AttachmentID})
		if err != nil {
			return fmt.Errorf("replace note file %s: %w", m.AttachmentID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("replace note file %s: %w", m.AttachmentID, apperrs.ErrNotFound)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// DeleteNote has no foreign key to lean on (messages.attachment_id has none), so it deletes the file by hand.
func (r *ChatRepo) DeleteNote(ctx context.Context, m *chat.Message, imageIDs []string, deleterID string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DeleteMessage(ctx, sqlcgen.DeleteMessageParams{
			DeletedAt: sql.NullInt64{Int64: deletedAt.Unix(), Valid: true}, UpdatedAt: deletedAt.Unix(), ID: m.ID,
		})
		if err != nil {
			return fmt.Errorf("delete note %s: %w", m.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("delete note %s: %w", m.ID, apperrs.ErrNotFound)
		}
		if _, err := q.DeleteAttachment(ctx, m.AttachmentID); err != nil {
			return fmt.Errorf("delete note file %s: %w", m.AttachmentID, err)
		}
		if len(imageIDs) > 0 {
			err := q.DeleteNoteImages(ctx, sqlcgen.DeleteNoteImagesParams{
				ConversationID: nullString(m.ConversationID), AuthorID: m.AuthorID, DeleterID: deleterID, Ids: imageIDs,
			})
			if err != nil {
				return fmt.Errorf("delete images of note %s: %w", m.ID, err)
			}
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) IsNoteFile(ctx context.Context, conversationID, attachmentID string) (bool, error) {
	ok, err := r.q.IsNoteFile(ctx, sqlcgen.IsNoteFileParams{ConversationID: conversationID, AttachmentID: nullString(attachmentID)})
	if err != nil {
		return false, fmt.Errorf("is note file %s: %w", attachmentID, err)
	}
	return ok, nil
}

// SetAgentThread persists a conversation's durable T3 thread id (ticket 13).
func (r *ChatRepo) SetAgentThread(ctx context.Context, conversationID, threadID string) error {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) (err error) {
		n, err = r.q.WithTx(tx).SetAgentThread(ctx, sqlcgen.SetAgentThreadParams{AgentThreadID: threadID, ID: conversationID})
		return err
	})
	if err != nil {
		return fmt.Errorf("set agent thread for conversation %s: %w", conversationID, classifyWriteErr(err))
	}
	if n == 0 {
		return fmt.Errorf("set agent thread for conversation %s: %w", conversationID, apperrs.ErrNotFound)
	}
	return nil
}

// keptForever is a receipt's time that no retention pass reaches: the last second a stored time may hold.
var keptForever = time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC).Unix()

// agentPromptReceipts is the range of event_id holding the receipt of what the Agent's prompts of one conversation held.
func agentPromptReceipts(conversationID string) (from, to string) {
	return "agent.prompt:" + conversationID + ":", "agent.prompt:" + conversationID + ";"
}

// SetAgentSynced notes that a prompt held the messages in held, the newest of them made at at.
func (r *ChatRepo) SetAgentSynced(ctx context.Context, conversationID string, at time.Time, held []string) error {
	var n int64
	receipts, end := agentPromptReceipts(conversationID)
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) (err error) {
		q := r.q.WithTx(tx)
		if n, err = q.SetAgentSyncedAt(ctx, sqlcgen.SetAgentSyncedAtParams{At: at.Unix(), ID: conversationID}); err != nil || n == 0 {
			return err
		}
		if err := q.RecordAgentPrompt(ctx, sqlcgen.RecordAgentPromptParams{Receipts: receipts, KeptUntil: keptForever, Held: idsJSON(held)}); err != nil {
			return err
		}
		return q.DropOlderAgentPrompts(ctx, sqlcgen.DropOlderAgentPromptsParams{Receipts: receipts, ReceiptsEnd: end})
	})
	if err != nil {
		return fmt.Errorf("set agent synced at for conversation %s: %w", conversationID, classifyWriteErr(err))
	}
	if n == 0 {
		return fmt.Errorf("set agent synced at for conversation %s: %w", conversationID, apperrs.ErrNotFound)
	}
	return nil
}

func (r *ChatRepo) ConversationsWithOpenAgentTurns(ctx context.Context) ([]string, error) {
	ids, err := r.q.ListConversationsWithOpenAgentTurns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list conversations with open agent turns: %w", err)
	}
	return ids, nil
}

// SetAgentSeen records the newest harness turn Nexul saw end on a conversation's agent thread (ADR 0127).
func (r *ChatRepo) SetAgentSeen(ctx context.Context, conversationID, marker string) error {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) (err error) {
		n, err = r.q.WithTx(tx).SetAgentSeen(ctx, sqlcgen.SetAgentSeenParams{AgentSeen: marker, ID: conversationID})
		return err
	})
	if err != nil {
		return fmt.Errorf("set agent seen for conversation %s: %w", conversationID, classifyWriteErr(err))
	}
	if n == 0 {
		return fmt.Errorf("set agent seen for conversation %s: %w", conversationID, apperrs.ErrNotFound)
	}
	return nil
}

// GetConversationByAgentThread is the conversation whose agent thread is threadID.
func (r *ChatRepo) GetConversationByAgentThread(ctx context.Context, threadID string) (*chat.Conversation, error) {
	row, err := r.q.GetConversationByAgentThread(ctx, threadID)
	if err != nil {
		return nil, fmt.Errorf("get conversation for agent thread %s: %w", threadID, notFoundIfNoRows(err))
	}
	return toConversation(row), nil
}

func (r *ChatRepo) GetMessage(ctx context.Context, id string) (*chat.Message, error) {
	row, err := r.q.GetMessage(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get message %s: %w", id, notFoundIfNoRows(err))
	}
	m, err := toMessage(row)
	if err != nil {
		return nil, err
	}
	if err := r.attachReactions(ctx, []*chat.Message{m}); err != nil {
		return nil, err
	}
	return m, nil
}

func (r *ChatRepo) ListMessages(ctx context.Context, conversationID string, limit int) ([]*chat.Message, error) {
	rows, err := r.q.ListMessages(ctx, sqlcgen.ListMessagesParams{ConversationID: conversationID, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list messages for conversation %s: %w", conversationID, err)
	}
	// The query takes the newest rows so a long thread keeps its latest messages; callers read them oldest-first.
	slices.Reverse(rows)
	ms, err := toMessages(rows)
	if err != nil {
		return nil, err
	}
	if err := r.attachReactions(ctx, ms); err != nil {
		return nil, err
	}
	return ms, nil
}

func (r *ChatRepo) ListNotes(ctx context.Context, conversationID string) ([]*chat.Message, error) {
	rows, err := r.q.ListNotes(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list notes for conversation %s: %w", conversationID, err)
	}
	return toMessages(rows)
}

// PageLiveMessages reads one window of a conversation's live messages, newest first, and how many it holds.
func (r *ChatRepo) PageLiveMessages(ctx context.Context, conversationID string, w paging.Window) ([]*chat.Message, int, error) {
	rows, err := r.q.ListLiveMessagesNewestFirst(ctx, sqlcgen.ListLiveMessagesNewestFirstParams{
		ConversationID: conversationID, Limit: int64(w.Limit), Offset: int64(w.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("page messages for conversation %s: %w", conversationID, err)
	}
	total, err := r.q.CountLiveMessages(ctx, conversationID)
	if err != nil {
		return nil, 0, fmt.Errorf("count messages for conversation %s: %w", conversationID, err)
	}
	ms, err := toMessages(rows)
	if err != nil {
		return nil, 0, err
	}
	if err := r.attachReactions(ctx, ms); err != nil {
		return nil, 0, err
	}
	return ms, int(total), nil
}

// attachReactions batch-fills Reactions on every live message, one query for the page; a deleted message keeps none.
func (r *ChatRepo) attachReactions(ctx context.Context, ms []*chat.Message) error {
	byID := make(map[string]*chat.Message, len(ms))
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		if m.DeletedAt != nil {
			continue
		}
		byID[m.ID] = m
		ids = append(ids, m.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.q.ListMessageReactions(ctx, ids)
	if err != nil {
		return fmt.Errorf("list message reactions: %w", err)
	}
	for _, row := range rows {
		m := byID[row.MessageID]
		i := slices.IndexFunc(m.Reactions, func(re chat.Reaction) bool { return re.Emoji == row.Emoji })
		if i < 0 {
			m.Reactions = append(m.Reactions, chat.Reaction{Emoji: row.Emoji})
			i = len(m.Reactions) - 1
		}
		m.Reactions[i].UserIDs = append(m.Reactions[i].UserIDs, row.UserID)
	}
	return nil
}

func (r *ChatRepo) SetReaction(ctx context.Context, messageID, userID, emoji string, reacted bool, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := writeReaction(ctx, r.q.WithTx(tx), messageID, userID, emoji, reacted, at)
		if err != nil {
			return fmt.Errorf("set reaction %s on message %s: %w", emoji, messageID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// QuestionAsker is who the Agent question requestID on the conversation was asked for; ErrNotFound for no such card.
func (r *ChatRepo) QuestionAsker(ctx context.Context, conversationID, requestID string) (string, error) {
	id, err := r.q.ChatQuestionAsker(ctx, sqlcgen.ChatQuestionAskerParams{ConversationID: conversationID, RequestID: requestID})
	if err != nil {
		return "", fmt.Errorf("find question %s in conversation %s: %w", requestID, conversationID, notFoundIfNoRows(err))
	}
	return id, nil
}

// ListMessagesSince returns a conversation's non-deleted messages created after since, or stored after the last one a prompt
// held, oldest-first.
func (r *ChatRepo) ListMessagesSince(ctx context.Context, conversationID string, since time.Time) ([]*chat.Message, error) {
	receipts, end := agentPromptReceipts(conversationID)
	rows, err := r.q.ListMessagesSince(ctx, sqlcgen.ListMessagesSinceParams{ConversationID: conversationID, Since: since.Unix(), Receipts: receipts, ReceiptsEnd: end})
	if err != nil {
		return nil, fmt.Errorf("list messages since %s for conversation %s: %w", since, conversationID, err)
	}
	return toMessages(rows)
}

func (r *ChatRepo) UpdateMessage(ctx context.Context, id, body string, mentions []chat.Mention, editedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		mentionsJSON, err := json.Marshal(mentions)
		if err != nil {
			return fmt.Errorf("marshal mentions: %w", err)
		}
		n, err := r.q.WithTx(tx).UpdateMessage(ctx, sqlcgen.UpdateMessageParams{
			Body: body, Mentions: string(mentionsJSON),
			EditedAt: sql.NullInt64{Int64: editedAt.Unix(), Valid: true}, UpdatedAt: editedAt.Unix(), ID: id,
		})
		if err != nil {
			return fmt.Errorf("update message %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("update message %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// SetMessageResolved resolves a live comment as by, or reopens it when at is nil, enqueueing evts in the same transaction.
func (r *ChatRepo) SetMessageResolved(ctx context.Context, id, by string, at *time.Time, updatedAt time.Time, evts ...eventbus.OutboxEvent) error {
	params := sqlcgen.SetMessageResolvedParams{ID: id, UpdatedAt: updatedAt.Unix()}
	if at != nil {
		params.ResolvedAt = sql.NullInt64{Int64: at.Unix(), Valid: true}
		params.ResolvedBy = sql.NullString{String: by, Valid: true}
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetMessageResolved(ctx, params)
		if err != nil {
			return fmt.Errorf("resolve comment %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("resolve comment %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

// ListLineComments returns a ticket thread's newest live comments on a diff's lines, oldest first, at most limit.
func (r *ChatRepo) ListLineComments(ctx context.Context, conversationID string, limit int) ([]*chat.Message, error) {
	rows, err := r.q.ListLineComments(ctx, sqlcgen.ListLineCommentsParams{ConversationID: conversationID, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list line comments of conversation %s: %w", conversationID, err)
	}
	slices.Reverse(rows)
	ms, err := toMessages(rows)
	if err != nil {
		return nil, err
	}
	return ms, r.attachReactions(ctx, ms)
}

// ListDocComments returns one window of a doc thread's live comments and replies oldest first, only the open ones when
// openOnly, and how many there are.
func (r *ChatRepo) ListDocComments(ctx context.Context, conversationID string, openOnly bool, w paging.Window) ([]*chat.Message, int, error) {
	rows, err := r.q.ListDocComments(ctx, sqlcgen.ListDocCommentsParams{ConversationID: conversationID, OpenOnly: openOnly, MaxRows: int64(w.Limit), Skip: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list comments of conversation %s: %w", conversationID, err)
	}
	total, err := r.q.CountDocComments(ctx, sqlcgen.CountDocCommentsParams{ConversationID: conversationID, OpenOnly: openOnly})
	if err != nil {
		return nil, 0, fmt.Errorf("count comments of conversation %s: %w", conversationID, err)
	}
	ms, err := toMessages(rows)
	if err != nil {
		return nil, 0, err
	}
	return ms, int(total), r.attachReactions(ctx, ms)
}

func writeReaction(ctx context.Context, q *sqlcgen.Queries, messageID, userID, emoji string, reacted bool, at time.Time) (int64, error) {
	if !reacted {
		return q.DeleteMessageReaction(ctx, sqlcgen.DeleteMessageReactionParams{MessageID: messageID, Emoji: emoji, UserID: userID})
	}
	return q.InsertMessageReaction(ctx, sqlcgen.InsertMessageReactionParams{MessageID: messageID, Emoji: emoji, UserID: userID, CreatedAt: at.Unix()})
}

// DeleteMessage soft-deletes: body/mentions cleared, deleted_at stamped, row stays to keep message order.
func (r *ChatRepo) DeleteMessage(ctx context.Context, id string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteMessage(ctx, sqlcgen.DeleteMessageParams{
			DeletedAt: sql.NullInt64{Int64: deletedAt.Unix(), Valid: true}, UpdatedAt: deletedAt.Unix(), ID: id,
		})
		if err != nil {
			return fmt.Errorf("delete message %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("delete message %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func (r *ChatRepo) MarkRead(ctx context.Context, conversationID, userID string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).MarkRead(ctx, sqlcgen.MarkReadParams{UserID: userID, ConversationID: conversationID, LastReadAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("mark conversation %s read for user %s: %w", conversationID, userID, classifyWriteErr(err))
		}
		return nil
	})
}

// UnreadCounts counts messages newer than the read cursor per conversation that has any.
func (r *ChatRepo) UnreadCounts(ctx context.Context, workspaceID, userID string) ([]chat.UnreadCount, error) {
	rows, err := r.q.UnreadCounts(ctx, sqlcgen.UnreadCountsParams{UserID: userID, WorkspaceID: workspaceID})
	if err != nil {
		return nil, fmt.Errorf("unread counts for user %s: %w", userID, err)
	}
	out, cs := make([]chat.UnreadCount, 0, len(rows)), make([]*chat.Conversation, 0, len(rows))
	for _, row := range rows {
		c := toConversation(row.Conversation)
		c.TicketProjectID = row.TicketProject
		out, cs = append(out, chat.UnreadCount{Conversation: c, Count: int(row.Count)}), append(cs, c)
	}
	if err := r.attachParticipants(ctx, cs); err != nil {
		return nil, fmt.Errorf("attach participants: %w", err)
	}
	return out, nil
}

func toConversation(row sqlcgen.Conversation) *chat.Conversation {
	return &chat.Conversation{
		ID: row.ID, WorkspaceID: row.WorkspaceID, Kind: chat.Kind(row.Kind), Name: row.Name,
		TicketID: row.TicketID.String, DocID: row.DocID.String, ProjectID: row.ProjectID.String, StackID: row.StackID.String, ParentMessageID: row.ParentMessageID, CreatedBy: row.CreatedBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
		AgentThreadID: row.AgentThreadID, AgentSyncedAt: time.Unix(row.AgentSyncedAt, 0).UTC(), AgentSeen: row.AgentSeen, General: row.IsGeneral != 0,
		Private: row.Private != 0,
	}
}

func toMessage(row sqlcgen.Message) (*chat.Message, error) {
	m := &chat.Message{
		ID: row.ID, ConversationID: row.ConversationID, AuthorID: row.AuthorID, AuthorKind: chat.AuthorKind(row.AuthorKind),
		Body: row.Body, AttachmentID: row.AttachmentID.String, Via: row.Via, TicketID: row.TicketID.String,
		AuthorName: row.AuthorName.String, AuthorAvatarURL: row.AuthorAvatarUrl.String,
		Anchor: row.Anchor.String, ReplyTo: row.ReplyTo.String, ResolvedBy: row.ResolvedBy.String,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.ResolvedAt.Valid {
		m.ResolvedAt = atPtr(time.Unix(row.ResolvedAt.Int64, 0).UTC())
	}
	if row.Embeds.Valid {
		m.Embeds = json.RawMessage(row.Embeds.String)
	}
	if err := json.Unmarshal([]byte(row.Mentions), &m.Mentions); err != nil {
		return nil, fmt.Errorf("unmarshal mentions for message %s: %w", m.ID, err)
	}
	if row.Handoffs.Valid {
		if err := json.Unmarshal([]byte(row.Handoffs.String), &m.Handoffs); err != nil {
			return nil, fmt.Errorf("unmarshal hand-offs for message %s: %w", m.ID, err)
		}
	}
	if row.DiffLine.Valid {
		if err := json.Unmarshal([]byte(row.DiffLine.String), &m.DiffLine); err != nil {
			return nil, fmt.Errorf("unmarshal diff line of message %s: %w", m.ID, err)
		}
	}
	if row.EditedAt.Valid {
		m.EditedAt = atPtr(time.Unix(row.EditedAt.Int64, 0).UTC())
	}
	if row.AskStatus.Valid {
		m.Ask = &chat.Ask{TargetID: row.AskTargetID.String, Status: chat.AskStatus(row.AskStatus.String), ReplyMessageID: row.AskReplyID.String}
		if row.AskDecidedAt.Valid {
			m.Ask.DecidedAt = atPtr(time.Unix(row.AskDecidedAt.Int64, 0).UTC())
		}
	}
	if row.DeletedAt.Valid {
		m.DeletedAt = atPtr(time.Unix(row.DeletedAt.Int64, 0).UTC())
	}
	return m, nil
}

func toMessages(rows []sqlcgen.Message) ([]*chat.Message, error) {
	out := make([]*chat.Message, 0, len(rows))
	for _, row := range rows {
		m, err := toMessage(row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func enqueueChatOutbox(ctx context.Context, tx *sql.Tx, evts []eventbus.OutboxEvent) error {
	for _, evt := range evts {
		if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChatRepo) DecideAsk(ctx context.Context, id, status string, at time.Time, evt func(*chat.Message) eventbus.OutboxEvent, request *chat.Message, requested ...eventbus.OutboxEvent) (*chat.Message, error) {
	var out *chat.Message
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DecideAsk(ctx, sqlcgen.DecideAskParams{ToStatus: sql.NullString{String: status, Valid: true}, DecidedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, ID: id})
		if err != nil {
			return fmt.Errorf("decide ask %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("decide ask %s: %w", id, apperrs.ErrConflict)
		}
		if out, err = askMessage(ctx, q, id); err != nil {
			return err
		}
		if request != nil {
			if err := insertMessage(ctx, q, request); err != nil {
				return err
			}
		}
		return enqueueChatOutbox(ctx, tx, append([]eventbus.OutboxEvent{evt(out)}, requested...))
	})
	return out, err
}

func (r *ChatRepo) FailAsk(ctx context.Context, id string, at time.Time, evt func(*chat.Message) eventbus.OutboxEvent) (bool, error) {
	failed := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.FailAsk(ctx, sqlcgen.FailAskParams{At: at.Unix(), ID: id})
		if err != nil {
			return fmt.Errorf("fail ask %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		failed = true
		m, err := askMessage(ctx, q, id)
		if err != nil {
			return err
		}
		return enqueueChatOutbox(ctx, tx, []eventbus.OutboxEvent{evt(m)})
	})
	return failed, err
}

func (r *ChatRepo) ListAcceptedAsks(ctx context.Context) ([]string, error) {
	ids, err := r.q.ListAcceptedAsks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accepted asks: %w", err)
	}
	return ids, nil
}

// withinAskFloor refuses an ask while another between the two members is open in the conversation, and one past
// chat.MaxAsksPerDay from its author to its member, both counted in the insert's own transaction so two at once
// cannot both pass.
func withinAskFloor(ctx context.Context, q *sqlcgen.Queries, m *chat.Message) error {
	if m.Ask == nil {
		return nil
	}
	open, err := q.CountOpenAsksBetween(ctx, sqlcgen.CountOpenAsksBetweenParams{
		ConversationID: m.ConversationID, A: m.AuthorID, B: sql.NullString{String: m.Ask.TargetID, Valid: true}, Fresh: m.CreatedAt.Add(-chat.AskTimeout).Unix(),
	})
	if err != nil {
		return fmt.Errorf("count open asks: %w", err)
	}
	if open > 0 {
		return chat.ErrAskOpen
	}
	got, err := q.AsksFromSince(ctx, sqlcgen.AsksFromSinceParams{
		AuthorID: m.AuthorID, TargetID: sql.NullString{String: m.Ask.TargetID, Valid: true}, Since: m.CreatedAt.Add(-24 * time.Hour).Unix(),
	})
	if err != nil {
		return fmt.Errorf("count asks: %w", err)
	}
	if got.N >= chat.MaxAsksPerDay {
		next := time.Unix(got.Oldest, 0).UTC().Add(24 * time.Hour)
		return fmt.Errorf("%w: %d asks a day from one member's agent to another; the next is allowed at %s UTC", apperrs.ErrConflict,
			chat.MaxAsksPerDay, next.Format("2 January 15:04"))
	}
	return nil
}

// CreateAgentReply stores an Agent reply and, when askID names the accepted ask to its author in the conversation,
// closes that ask with it in the same transaction, marking the reply as one; no other ask is touched, an empty askID
// closes none, and a failed insert leaves the ask open.
func (r *ChatRepo) CreateAgentReply(ctx context.Context, m *chat.Message, askID string, askEvt, createdEvt func(*chat.Message) eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		id, err := "", error(sql.ErrNoRows)
		if askID != "" {
			id, err = q.ReplyToAsk(ctx, sqlcgen.ReplyToAskParams{
				ReplyID: sql.NullString{String: m.ID, Valid: true}, At: m.CreatedAt.Unix(), AskID: askID, ConversationID: m.ConversationID,
				TargetID: sql.NullString{String: m.AuthorID, Valid: true},
			})
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("reply to ask in %s: %w", m.ConversationID, classifyWriteErr(err))
		}
		replied := err == nil
		if replied {
			m.Via = chat.ViaAskReply
		}
		if err := insertMessage(ctx, q, m); err != nil {
			return err
		}
		evts := []eventbus.OutboxEvent{createdEvt(m)}
		if replied {
			ask, err := askMessage(ctx, q, id)
			if err != nil {
				return err
			}
			evts = append(evts, askEvt(ask))
		}
		return enqueueChatOutbox(ctx, tx, evts)
	})
}

func askMessage(ctx context.Context, q *sqlcgen.Queries, id string) (*chat.Message, error) {
	row, err := q.GetMessage(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get ask %s: %w", id, notFoundIfNoRows(err))
	}
	return toMessage(row)
}

func (r *ChatRepo) CountOpenAsks(ctx context.Context, conversationID, a, b string, fresh time.Time) (int, error) {
	n, err := r.q.CountOpenAsksBetween(ctx, sqlcgen.CountOpenAsksBetweenParams{
		ConversationID: conversationID, A: a, B: sql.NullString{String: b, Valid: true}, Fresh: fresh.Unix(),
	})
	return int(n), err
}

func (r *ChatRepo) CountAsksSince(ctx context.Context, a, b string, since time.Time) (int, error) {
	n, err := r.q.CountAsksBetweenSince(ctx, sqlcgen.CountAsksBetweenSinceParams{Since: since.Unix(), A: a, B: sql.NullString{String: b, Valid: true}})
	return int(n), err
}
