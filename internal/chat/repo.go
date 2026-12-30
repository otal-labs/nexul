package chat

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// DocAccess is chat's consumer-side seam onto access (ADR 0017), gating a doc_thread conversation's
// listing, messages, and get-or-create by docs:thread (ADR 0057); wired to access.Service.Can.
type DocAccess interface {
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
	// CanDocs answers Can for each of docIDs at the cost of one check; an empty projectID reads where each doc lives.
	CanDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action) (map[string]bool, error)
	// DocsWith is what a list filters docs by in SQL for action: a doc passes exactly when CanDocs would.
	DocsWith(ctx context.Context, userID, projectID string, action permissions.Action) (permissions.DocReach, error)
}

// ConversationPage is what PageConversations filters by: the conversations checked row by row, and the access that
// decides doc and ticket threads in SQL.
type ConversationPage struct {
	WorkspaceID string
	UserID      string
	// Checked are the channels, DMs and project threads the per-row checks let through.
	Checked []string
	// Docs reaches the doc threads listed; nil lists none.
	Docs *permissions.DocReach
	// TicketProjects holds the ticket threads UserID joined to those projects, unless AllTickets lists every one.
	TicketProjects []string
	AllTickets     bool
	// Kinds narrows the list, and so its total, to those kinds; empty keeps every kind.
	Kinds []Kind
}

// ReviewFolders answers whether the caller's edits to a doc wait for review there, false on a person's own session (ADR 0274).
type ReviewFolders interface {
	ReviewRequired(ctx context.Context, docID string) (bool, error)
}

// ConversationEvent builds an event about a new conversation from the row as written, called inside its transaction.
type ConversationEvent func(Conversation) eventbus.OutboxEvent

// Repo is the consumer-side persistence contract for chat; mutations carry outbox events.
type Repo interface {
	// CreateConversation surfaces a duplicate channel/thread as ErrConflict; callers re-fetch instead of failing.
	// A thread is written into the workspace of the ticket, doc or project it is about, which c then names.
	CreateConversation(ctx context.Context, c *Conversation, participantIDs []string, evts ...ConversationEvent) error
	GetConversation(ctx context.Context, id string) (*Conversation, error)
	// RenameConversation surfaces a duplicate channel name as ErrConflict, the same as CreateConversation.
	RenameConversation(ctx context.Context, id, name string, at time.Time, evts ...eventbus.OutboxEvent) error
	// DeleteConversation removes the conversation with its messages, participants, read state, attachments, and bots.
	DeleteConversation(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// SetChannelPrivate switches a channel and replaces its members in one transaction; a public channel keeps none.
	SetChannelPrivate(ctx context.Context, id string, private bool, memberIDs []string, at time.Time, evts ...eventbus.OutboxEvent) error
	// AddParticipants adds members to a conversation; someone already in it stays as they are.
	AddParticipants(ctx context.Context, id string, userIDs []string, at time.Time, evts ...eventbus.OutboxEvent) error
	// RemoveParticipants removes members from a conversation; someone not in it is skipped. Asked again in the write, a
	// private channel it would leave empty is LastMemberStays.
	RemoveParticipants(ctx context.Context, id string, userIDs []string, evts ...eventbus.OutboxEvent) error
	// GetTicketThread returns ErrNotFound if the thread hasn't been lazily created yet.
	GetTicketThread(ctx context.Context, ticketID string) (*Conversation, error)
	// HasTicketThreads batches the exists-check for many ticket ids into one query.
	HasTicketThreads(ctx context.Context, ticketIDs []string) (map[string]bool, error)
	// TicketThreadsIn is HasTicketThreads for every ticket of a project.
	TicketThreadsIn(ctx context.Context, projectID string) (map[string]bool, error)
	// GetDocThread returns ErrNotFound if the thread hasn't been lazily created yet.
	GetDocThread(ctx context.Context, docID string) (*Conversation, error)
	// GetInterviewThread returns ErrNotFound if the project's interview thread hasn't been lazily created yet.
	GetInterviewThread(ctx context.Context, projectID string) (*Conversation, error)
	// GetStackThread returns ErrNotFound if the stack's thread hasn't been lazily created yet.
	GetStackThread(ctx context.Context, stackID string) (*Conversation, error)
	// ListConversationsForUser includes every workspace channel plus conversations with an explicit participant row, of
	// kinds alone when any are named.
	ListConversationsForUser(ctx context.Context, workspaceID, userID string, kinds ...Kind) ([]*Conversation, error)
	// ListChannels is every text channel of a workspace, private ones included.
	ListChannels(ctx context.Context, workspaceID string) ([]*Conversation, error)
	// ListMemberConversationsForUser is ListConversationsForUser without its doc and ticket threads.
	ListMemberConversationsForUser(ctx context.Context, workspaceID, userID string) ([]*Conversation, error)
	// PageConversations reads one window of the conversations p lets through, oldest first, and how many there are.
	PageConversations(ctx context.Context, p ConversationPage, w paging.Window) ([]*Conversation, int, error)
	// LastMessages is each conversation's newest live message by its id, a long body cut; a conversation with none is left out.
	LastMessages(ctx context.Context, conversationIDs []string) (map[string]*Message, error)

	// SetAgentThread is set on the first agent turn, and again if the backend transparently recreates a gone thread.
	SetAgentThread(ctx context.Context, conversationID, threadID string) error
	// SetAgentSynced notes the messages a prompt held, set once a turn's prompt reaches the harness, so the next mention only sends what's new.
	SetAgentSynced(ctx context.Context, conversationID string, at time.Time, held []string) error
	// SetAgentSeen records the newest harness turn Nexul saw end on the conversation's agent thread.
	SetAgentSeen(ctx context.Context, conversationID, marker string) error
	// ConversationsWithOpenAgentTurns are the ids of the conversations whose agent marker records turns under way.
	ConversationsWithOpenAgentTurns(ctx context.Context) ([]string, error)
	// GetConversationByAgentThread is the conversation whose agent thread is threadID; ErrNotFound for none.
	GetConversationByAgentThread(ctx context.Context, threadID string) (*Conversation, error)

	CreateMessage(ctx context.Context, m *Message, evts ...eventbus.OutboxEvent) error
	// CreateBotMessage inserts a bot's message, counts the post on its live bot, and records audit as the bot's action,
	// in one transaction; ErrNotFound once the bot is deleted.
	CreateBotMessage(ctx context.Context, m *Message, audit string, evts ...eventbus.OutboxEvent) error
	GetMessage(ctx context.Context, id string) (*Message, error)
	// NoteOpen is whether the message has a file and is not deleted, for a check made on every keystroke.
	NoteOpen(ctx context.Context, id string) (bool, error)
	// ListMessages returns a conversation's messages oldest-first, capped at limit.
	ListMessages(ctx context.Context, conversationID string, limit int) ([]*Message, error)
	// PageLiveMessages returns one window of a conversation's messages that are not deleted, newest first, and how many
	// there are.
	PageLiveMessages(ctx context.Context, conversationID string, w paging.Window) ([]*Message, int, error)
	// ListNotes returns a conversation's notes that are not deleted, newest first.
	ListNotes(ctx context.Context, conversationID string) ([]*Message, error)
	// ListMessagesSince returns only messages newer than since or stored after those the last prompt held, for agent turn context of what's new.
	ListMessagesSince(ctx context.Context, conversationID string, since time.Time) ([]*Message, error)
	// QuestionAsker is who the Agent question requestID was asked for, from its card; ErrNotFound for none.
	QuestionAsker(ctx context.Context, conversationID, requestID string) (string, error)
	// SetMessageResolved resolves a live comment as by at, or reopens it when at is nil, enqueueing evts in the same transaction.
	SetMessageResolved(ctx context.Context, id, by string, at *time.Time, updatedAt time.Time, evts ...eventbus.OutboxEvent) error
	// ListLineComments returns a ticket thread's newest live comments on a diff's lines, oldest first, at most limit.
	ListLineComments(ctx context.Context, conversationID string, limit int) ([]*Message, error)
	// ListDocComments returns a doc thread's live comments and replies oldest first, only the open ones when openOnly.
	ListDocComments(ctx context.Context, conversationID string, openOnly bool, w paging.Window) ([]*Message, int, error)
	// DecideAsk moves an asked ask to status and returns the message, enqueueing evt in the same transaction; ErrConflict
	// when it is no longer asked. An agreed one's request to the Agent, nil when declined, is stored with it and never apart.
	DecideAsk(ctx context.Context, id, status string, at time.Time, evt func(*Message) eventbus.OutboxEvent, request *Message, requested ...eventbus.OutboxEvent) (*Message, error)
	// FailAsk moves an accepted ask to failed and writes evt for it; false when it was no longer accepted.
	FailAsk(ctx context.Context, id string, at time.Time, evt func(*Message) eventbus.OutboxEvent) (bool, error)
	// ListAcceptedAsks lists the ids of the asks a member agreed to that have no answer yet.
	ListAcceptedAsks(ctx context.Context) ([]string, error)
	// CreateAgentReply stores an Agent reply and, when askID names the accepted ask to its author in its conversation,
	// closes that ask with it in the same transaction; an empty askID closes none.
	CreateAgentReply(ctx context.Context, m *Message, askID string, askEvt, createdEvt func(*Message) eventbus.OutboxEvent) error
	// CountOpenAsks counts the asks between a and b, either way, in the conversation still open since fresh.
	CountOpenAsks(ctx context.Context, conversationID, a, b string, fresh time.Time) (int, error)
	// CountAsksSince counts every ask between a and b, either way, asked since.
	CountAsksSince(ctx context.Context, a, b string, since time.Time) (int, error)
	// UpdateMessage enqueues the given outbox events in the same transaction; the message must exist.
	UpdateMessage(ctx context.Context, id, body string, mentions []Mention, editedAt time.Time, evts ...eventbus.OutboxEvent) error
	// DeleteMessage soft-deletes so thread ordering survives; enqueues outbox events in the same transaction.
	DeleteMessage(ctx context.Context, id string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error
	// SetReaction adds or removes userID's emoji on a message; the events are enqueued only when that changed a row.
	SetReaction(ctx context.Context, messageID, userID, emoji string, reacted bool, at time.Time, evts ...eventbus.OutboxEvent) error

	// CreateNote stores a note's file as an attachment of m's conversation and m pointing at it, in one transaction.
	CreateNote(ctx context.Context, m *Message, file *NoteFile, evts ...eventbus.OutboxEvent) error
	// ListNoteFiles returns the note files with the given attachment ids; an id with no file is left out.
	ListNoteFiles(ctx context.Context, attachmentIDs []string) ([]*NoteFile, error)
	// ReplaceNoteFile overwrites m's file with markdown and moves m's updated_at to at; ErrNotFound once m is deleted.
	ReplaceNoteFile(ctx context.Context, m *Message, markdown string, at time.Time, evts ...eventbus.OutboxEvent) error
	// DeleteNote soft-deletes m with its file, in one transaction, and those images of its conversation named by imageIDs
	// that m's author or deleterID uploaded and nothing else in the thread or its ticket's description shows.
	DeleteNote(ctx context.Context, m *Message, imageIDs []string, deleterID string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error
	// IsNoteFile reports whether a message of the conversation carries attachmentID as its note's file.
	IsNoteFile(ctx context.Context, conversationID, attachmentID string) (bool, error)

	// MarkRead advances userID's read cursor on conversationID to at (upsert).
	MarkRead(ctx context.Context, conversationID, userID string, at time.Time) error
	// UnreadCounts leaves out a conversation with nothing unread, so a person's quiet ones cost no row.
	UnreadCounts(ctx context.Context, workspaceID, userID string) ([]UnreadCount, error)

	CreateScheduledMessage(ctx context.Context, m *ScheduledMessage, evts ...eventbus.OutboxEvent) error
	GetScheduledMessage(ctx context.Context, id string) (*ScheduledMessage, error)
	// UpdateScheduledMessage saves m's body, times, repeat and timezone over read, the message as it was read; ErrConflict
	// once it was sent or changed since, ErrNotFound once it is gone.
	UpdateScheduledMessage(ctx context.Context, m, read *ScheduledMessage, evts ...eventbus.OutboxEvent) error
	DeleteScheduledMessage(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// PageScheduledMessages returns one window of authorID's scheduled messages in a conversation, soonest first, and
	// how many there are.
	PageScheduledMessages(ctx context.Context, conversationID, authorID string, w paging.Window) ([]*ScheduledMessage, int, error)
	// ScheduledMessagesDue returns up to limit scheduled messages due by now, soonest first.
	ScheduledMessagesDue(ctx context.Context, now time.Time, limit int) ([]*ScheduledMessage, error)
	// NextScheduledMessage is the soonest send of any scheduled message; ok is false with none planned.
	NextScheduledMessage(ctx context.Context) (at time.Time, ok bool, err error)
	// SendScheduledMessage posts msg for m and moves m to next, or removes m when next is zero, in one transaction;
	// ErrConflict when m was changed or removed since it was read, so nothing posts twice.
	SendScheduledMessage(ctx context.Context, m *ScheduledMessage, msg *Message, next time.Time, evts ...eventbus.OutboxEvent) error
}

// UnreadCount is a conversation with messages its reader has not seen, and how many.
type UnreadCount struct {
	Conversation *Conversation
	Count        int
}
