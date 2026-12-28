package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var fixedNow = time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory chat.Repo for use-case tests.
type fakeRepo struct {
	mu            sync.Mutex
	conversations map[string]*Conversation
	participants  map[string]map[string]bool // conversationID -> userID -> true
	messages      map[string]*Message
	files         map[string]*NoteFile
	scheduled     map[string]*ScheduledMessage
	unreadState   map[string]map[string]int64 // conversationID -> userID -> last_read_at unix
	events        []eventbus.OutboxEvent
	audits        []string

	createConversationErr error
	createMessageErr      error
	updateMessageErr      error
	deleteMessageErr      error
	markReadErr           error
	unreadCountsErr       error
	projectOf             map[string]string // ticket id to its project
	hasTicketThreadsErr   error
	membersErr            error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		conversations: map[string]*Conversation{},
		participants:  map[string]map[string]bool{},
		messages:      map[string]*Message{},
		unreadState:   map[string]map[string]int64{},
		files:         map[string]*NoteFile{},
		scheduled:     map[string]*ScheduledMessage{},
	}
}

func (f *fakeRepo) CreateConversation(_ context.Context, c *Conversation, participantIDs []string, evts ...ConversationEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createConversationErr != nil {
		return f.createConversationErr
	}
	for _, existing := range f.conversations {
		if duplicateConversation(existing, c) {
			return apperrs.ErrConflict
		}
	}
	cp := *c
	f.conversations[c.ID] = &cp
	set := map[string]bool{}
	for _, uid := range participantIDs {
		set[uid] = true
	}
	f.participants[c.ID] = set
	for _, evt := range evts {
		f.events = append(f.events, evt(*c))
	}
	return nil
}

// duplicateConversation mirrors the unique indexes: a channel name per workspace, one thread per ticket, doc, or project.
func duplicateConversation(existing, c *Conversation) bool {
	switch c.Kind {
	case KindChannel:
		return existing.WorkspaceID == c.WorkspaceID && existing.Kind == KindChannel && strings.EqualFold(existing.Name, c.Name)
	case KindTicketThread:
		return existing.TicketID == c.TicketID
	case KindDocThread:
		return existing.DocID == c.DocID
	case KindInterviewThread:
		return existing.Kind == KindInterviewThread && existing.ProjectID == c.ProjectID
	case KindStackThread:
		return existing.StackID == c.StackID
	}
	return false
}

func (f *fakeRepo) GetConversation(_ context.Context, id string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.conversations[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return f.withParticipants(c), nil
}

// withParticipants mirrors the real repo: a DM and a private channel carry their participant ids.
func (f *fakeRepo) withParticipants(c *Conversation) *Conversation {
	cp := *c
	cp.ParticipantIDs = nil
	if c.Kind == KindTicketThread {
		cp.TicketProjectID = "project-of-" + c.TicketID
	}
	if c.Kind != KindDM && !c.Private {
		return &cp
	}
	for uid := range f.participants[c.ID] {
		cp.ParticipantIDs = append(cp.ParticipantIDs, uid)
	}
	sort.Strings(cp.ParticipantIDs)
	return &cp
}

func (f *fakeRepo) SetChannelPrivate(_ context.Context, id string, private bool, memberIDs []string, at time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.membersErr != nil {
		return f.membersErr
	}
	c, ok := f.conversations[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	c.Private, c.UpdatedAt = private, at
	f.participants[id] = map[string]bool{}
	for _, uid := range memberIDs {
		f.participants[id][uid] = true
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) AddParticipants(_ context.Context, id string, userIDs []string, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.membersErr != nil {
		return f.membersErr
	}
	for _, uid := range userIDs {
		f.participants[id][uid] = true
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) RemoveParticipants(_ context.Context, id string, userIDs []string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.membersErr != nil {
		return f.membersErr
	}
	for _, uid := range userIDs {
		delete(f.participants[id], uid)
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) RenameConversation(_ context.Context, id, name string, at time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.conversations[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	renamed := *c
	renamed.Name = name
	for otherID, existing := range f.conversations {
		if otherID != id && duplicateConversation(existing, &renamed) {
			return apperrs.ErrConflict
		}
	}
	c.Name, c.UpdatedAt = name, at
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) DeleteConversation(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.conversations[id]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.conversations, id)
	for mid, m := range f.messages {
		if m.ConversationID == id {
			delete(f.messages, mid)
		}
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) GetChannelByName(_ context.Context, workspaceID, name string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.WorkspaceID == workspaceID && c.Kind == KindChannel && strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) GetTicketThread(_ context.Context, ticketID string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.Kind == KindTicketThread && c.TicketID == ticketID {
			return c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) GetDocThread(_ context.Context, docID string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.Kind == KindDocThread && c.DocID == docID {
			return c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) GetInterviewThread(_ context.Context, projectID string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.Kind == KindInterviewThread && c.ProjectID == projectID {
			return c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) GetStackThread(_ context.Context, stackID string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.Kind == KindStackThread && c.StackID == stackID {
			return c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) HasTicketThreads(_ context.Context, ticketIDs []string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hasTicketThreadsErr != nil {
		return nil, f.hasTicketThreadsErr
	}
	want := map[string]bool{}
	for _, id := range ticketIDs {
		want[id] = true
	}
	out := map[string]bool{}
	for _, c := range f.conversations {
		if c.Kind == KindTicketThread && want[c.TicketID] {
			out[c.TicketID] = true
		}
	}
	return out, nil
}

func (f *fakeRepo) TicketThreadsIn(_ context.Context, projectID string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for _, c := range f.conversations {
		if c.Kind == KindTicketThread && f.projectOf[c.TicketID] == projectID {
			out[c.TicketID] = true
		}
	}
	return out, nil
}

func (f *fakeRepo) ListConversationsForUser(_ context.Context, workspaceID, userID string, kinds ...Kind) ([]*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Conversation
	for _, c := range f.conversations {
		if c.WorkspaceID != workspaceID || (len(kinds) > 0 && !slices.Contains(kinds, c.Kind)) {
			continue
		}
		if c.Kind == KindChannel || c.Kind == KindVoiceChannel || c.Kind == KindDocThread || f.participants[c.ID][userID] {
			out = append(out, f.withParticipants(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *fakeRepo) ListChannels(ctx context.Context, workspaceID string) ([]*Conversation, error) {
	return f.ListConversationsForUser(ctx, workspaceID, "", KindChannel)
}

func (f *fakeRepo) ListMemberConversationsForUser(ctx context.Context, workspaceID, userID string) ([]*Conversation, error) {
	all, err := f.ListConversationsForUser(ctx, workspaceID, userID)
	return slices.DeleteFunc(all, func(c *Conversation) bool { return c.Kind == KindDocThread || c.Kind == KindTicketThread }), err
}

// PageConversations mirrors the real repo's filter with a doc reach of named docs alone, which is all fakeDocAccess grants.
func (f *fakeRepo) PageConversations(_ context.Context, p ConversationPage, w paging.Window) ([]*Conversation, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Conversation
	for _, c := range f.conversations {
		doc := c.Kind == KindDocThread && c.WorkspaceID == p.WorkspaceID && p.Docs != nil && slices.Contains(p.Docs.Allowed, c.DocID)
		ticket := c.Kind == KindTicketThread && c.WorkspaceID == p.WorkspaceID && f.participants[c.ID][p.UserID] && p.AllTickets
		if (len(p.Kinds) == 0 || slices.Contains(p.Kinds, c.Kind)) && (slices.Contains(p.Checked, c.ID) || doc || ticket) {
			out = append(out, f.withParticipants(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	start := min(w.Offset, len(out))
	return out[start:min(start+w.Limit, len(out))], len(out), nil
}

func (f *fakeRepo) CreateMessage(_ context.Context, m *Message, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createMessageErr != nil {
		return f.createMessageErr
	}
	if _, ok := f.conversations[m.ConversationID]; !ok {
		return apperrs.ErrConflict
	}
	if _, ok := f.messages[m.ID]; ok {
		return apperrs.ErrConflict
	}
	cp := *m
	f.messages[m.ID] = &cp
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) CreateBotMessage(ctx context.Context, m *Message, audit string, evts ...eventbus.OutboxEvent) error {
	if err := f.CreateMessage(ctx, m, evts...); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audits = append(f.audits, audit)
	return nil
}

func (f *fakeRepo) GetMessage(_ context.Context, id string) (*Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.messages[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (f *fakeRepo) ListMessages(_ context.Context, conversationID string, limit int) ([]*Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Message
	for _, m := range f.messages {
		if m.ConversationID == conversationID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) PageLiveMessages(_ context.Context, conversationID string, w paging.Window) ([]*Message, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Message
	for _, m := range f.messages {
		if m.ConversationID == conversationID && m.DeletedAt == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out[min(w.Offset, len(out)):min(w.Offset+w.Limit, len(out))], len(out), nil
}

func (f *fakeRepo) QuestionAsker(context.Context, string, string) (string, error) {
	return "", apperrs.ErrNotFound
}

func (f *fakeRepo) ListMessagesSince(_ context.Context, conversationID string, since time.Time) ([]*Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Message
	for _, m := range f.messages {
		if m.ConversationID == conversationID && m.DeletedAt == nil && m.CreatedAt.After(since) {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *fakeRepo) ListNotes(_ context.Context, conversationID string) ([]*Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Message
	for _, m := range f.messages {
		if m.ConversationID == conversationID && m.DeletedAt == nil && m.AuthorKind == AuthorAgent && m.AttachmentID != "" {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (f *fakeRepo) SetAgentThread(_ context.Context, conversationID, threadID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.conversations[conversationID]
	if !ok {
		return apperrs.ErrNotFound
	}
	c.AgentThreadID = threadID
	return nil
}

func (f *fakeRepo) SetAgentSynced(_ context.Context, conversationID string, at time.Time, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.conversations[conversationID]
	if !ok {
		return apperrs.ErrNotFound
	}
	c.AgentSyncedAt = at
	return nil
}

func (f *fakeRepo) SetAgentSeen(_ context.Context, conversationID, marker string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.conversations[conversationID]
	if !ok {
		return apperrs.ErrNotFound
	}
	c.AgentSeen = marker
	return nil
}

func (f *fakeRepo) ConversationsWithOpenAgentTurns(context.Context) ([]string, error) {
	return nil, nil
}

func (f *fakeRepo) GetConversationByAgentThread(_ context.Context, threadID string) (*Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conversations {
		if c.AgentThreadID == threadID {
			cp := *c
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) SetMessageResolved(_ context.Context, id, by string, at *time.Time, updatedAt time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.messages[id]
	if !ok || m.Anchor == "" || m.DeletedAt != nil {
		return apperrs.ErrNotFound
	}
	m.ResolvedAt, m.ResolvedBy, m.UpdatedAt = at, "", updatedAt
	if at != nil {
		m.ResolvedBy = by
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) ListLineComments(context.Context, string, int) ([]*Message, error) {
	return nil, nil
}

func (f *fakeRepo) ListDocComments(_ context.Context, conversationID string, openOnly bool, w paging.Window) ([]*Message, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []*Message{}
	for _, m := range f.messages {
		root := f.messages[cmp.Or(m.ReplyTo, m.ID)]
		if m.ConversationID != conversationID || m.DeletedAt != nil || root == nil || root.Anchor == "" || (openOnly && root.ResolvedAt != nil) {
			continue
		}
		cp := *m
		out = append(out, &cp)
	}
	slices.SortFunc(out, func(a, b *Message) int { return a.CreatedAt.Compare(b.CreatedAt) })
	total := len(out)
	out = out[min(w.Offset, total):min(w.Offset+w.Limit, total)]
	return out, total, nil
}

func (f *fakeRepo) UpdateMessage(_ context.Context, id, body string, mentions []Mention, editedAt time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateMessageErr != nil {
		return f.updateMessageErr
	}
	m, ok := f.messages[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	m.Body = body
	m.Mentions = mentions
	m.EditedAt = &editedAt
	m.UpdatedAt = editedAt
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) DeleteMessage(_ context.Context, id string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteMessageErr != nil {
		return f.deleteMessageErr
	}
	m, ok := f.messages[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	m.Body = ""
	m.Mentions = nil
	m.DeletedAt = &deletedAt
	m.UpdatedAt = deletedAt
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) SetReaction(_ context.Context, messageID, userID, emoji string, reacted bool, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.messages[messageID]
	if !ok {
		return apperrs.ErrNotFound
	}
	var next []Reaction
	changed := false
	for _, r := range m.Reactions {
		users := slices.DeleteFunc(slices.Clone(r.UserIDs), func(id string) bool { return !reacted && r.Emoji == emoji && id == userID })
		changed = changed || len(users) != len(r.UserIDs)
		if r.Emoji == emoji && reacted && !slices.Contains(users, userID) {
			users = append(users, userID)
			changed = true
		}
		if len(users) > 0 {
			next = append(next, Reaction{Emoji: r.Emoji, UserIDs: users})
		}
	}
	if reacted && !slices.ContainsFunc(m.Reactions, func(r Reaction) bool { return r.Emoji == emoji }) {
		next = append(next, Reaction{Emoji: emoji, UserIDs: []string{userID}})
		changed = true
	}
	m.Reactions = next
	if changed {
		f.events = append(f.events, evts...)
	}
	return nil
}

func (f *fakeRepo) CreateNote(ctx context.Context, m *Message, file *NoteFile, evts ...eventbus.OutboxEvent) error {
	if err := f.CreateMessage(ctx, m, evts...); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[file.ID] = file
	return nil
}

func (f *fakeRepo) ListNoteFiles(_ context.Context, ids []string) ([]*NoteFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*NoteFile
	for _, id := range ids {
		if file, ok := f.files[id]; ok {
			out = append(out, file)
		}
	}
	return out, nil
}

func (f *fakeRepo) DeleteNote(ctx context.Context, m *Message, _ []string, _ string, deletedAt time.Time, evts ...eventbus.OutboxEvent) error {
	if err := f.DeleteMessage(ctx, m.ID, deletedAt, evts...); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.files, m.AttachmentID)
	return nil
}

func (f *fakeRepo) ReplaceNoteFile(_ context.Context, m *Message, markdown string, at time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored, ok := f.messages[m.ID]
	if !ok || stored.DeletedAt != nil {
		return apperrs.ErrNotFound
	}
	stored.UpdatedAt = at
	f.files[m.AttachmentID] = &NoteFile{ID: m.AttachmentID, Name: f.files[m.AttachmentID].Name, Markdown: markdown}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) IsNoteFile(_ context.Context, _, attachmentID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.files[attachmentID]
	return ok, nil
}

func (f *fakeRepo) MarkRead(_ context.Context, conversationID, userID string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markReadErr != nil {
		return f.markReadErr
	}
	if f.unreadState[conversationID] == nil {
		f.unreadState[conversationID] = map[string]int64{}
	}
	f.unreadState[conversationID][userID] = at.Unix()
	return nil
}

func (f *fakeRepo) UnreadCounts(_ context.Context, workspaceID, userID string) ([]UnreadCount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unreadCountsErr != nil {
		return nil, f.unreadCountsErr
	}
	var out []UnreadCount
	for _, c := range f.conversations {
		if c.WorkspaceID != workspaceID {
			continue
		}
		if c.Kind != KindChannel && c.Kind != KindDocThread && !f.participants[c.ID][userID] {
			continue
		}
		lastRead := f.unreadState[c.ID][userID]
		count := 0
		for _, m := range f.messages {
			if m.ConversationID != c.ID || m.DeletedAt != nil || m.AuthorID == userID {
				continue
			}
			if m.CreatedAt.Unix() > lastRead {
				count++
			}
		}
		if count > 0 {
			out = append(out, UnreadCount{Conversation: f.withParticipants(c), Count: count})
		}
	}
	return out, nil
}

func (f *fakeRepo) eventsFor(topic string) []eventbus.OutboxEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []eventbus.OutboxEvent
	for _, e := range f.events {
		if e.Topic == topic {
			out = append(out, e)
		}
	}
	return out
}

func newTestService(repo *fakeRepo) *Service {
	s := NewService(repo, fakeThreads{})
	s.SetGate(allowGate{})
	s.now = func() time.Time { return fixedNow }
	return s
}

// allowGate lets every caller through, for tests about what happens past the permission check.
type allowGate struct{}

func (allowGate) Require(context.Context, string, permissions.Action) error { return nil }

func (allowGate) RequireProject(context.Context, string, permissions.Action) error { return nil }

// fakeDocAccess is an in-memory chat.DocAccess for doc thread permission tests; allowed keys "userID:docID".
type fakeDocAccess struct {
	allowed map[string]bool
	// denied holds "user:doc:action" checks refused even where allowed grants the doc.
	denied map[string]bool
	err    error
}

func newFakeDocAccess(allowed ...string) *fakeDocAccess {
	set := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		set[a] = true
	}
	return &fakeDocAccess{allowed: set}
}

func (f *fakeDocAccess) Can(_ context.Context, userID, docID string, action permissions.Action) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.allowed[userID+":"+docID] && !f.denied[userID+":"+docID+":"+string(action)], nil
}

func (f *fakeDocAccess) CanDocs(ctx context.Context, userID, _ string, docIDs []string, action permissions.Action) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range docIDs {
		ok, err := f.Can(ctx, userID, id, action)
		if err != nil {
			return nil, err
		}
		out[id] = ok
	}
	return out, nil
}

// DocsWith reaches exactly the docs allowed names for userID, with no project.
func (f *fakeDocAccess) DocsWith(_ context.Context, userID, _ string, action permissions.Action) (permissions.DocReach, error) {
	reach := permissions.DocReach{}
	for key := range f.allowed {
		docID, ok := strings.CutPrefix(key, userID+":")
		if ok && !f.denied[key+":"+string(action)] {
			reach.Allowed = append(reach.Allowed, docID)
		}
	}
	return reach, f.err
}

func newTestServiceWithDocAccess(repo *fakeRepo, access DocAccess) *Service {
	s := newTestService(repo)
	s.SetDocAccess(access)
	return s
}

func TestService_Refusals(t *testing.T) {
	ctx := context.Background()
	withDocs := func(repo *fakeRepo) *Service {
		return newTestServiceWithDocAccess(repo, newFakeDocAccess("u-1:"))
	}
	noDocs := func(repo *fakeRepo) *Service {
		return newTestServiceWithDocAccess(repo, newFakeDocAccess())
	}
	readOnly := func(repo *fakeRepo) *Service {
		access := newFakeDocAccess("u-1:doc-1")
		access.denied = map[string]bool{"u-1:doc-1:" + string(permissions.DocsThread): true}
		return newTestServiceWithDocAccess(repo, access)
	}
	tests := []struct {
		name string
		svc  func(repo *fakeRepo) *Service
		call func(s *Service, c *Conversation, m *Message) error
		want error
	}{
		{"create a channel without a workspace", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateChannel(ctx, "", "u-1", "eng")
			return err
		}, apperrs.ErrInvalid},
		{"create a channel without a creator", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateChannel(ctx, "w-1", "", "eng")
			return err
		}, apperrs.ErrInvalid},
		{"create a channel without a name", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateChannel(ctx, "w-1", "u-1", "  ")
			return err
		}, apperrs.ErrInvalid},
		{"create a channel whose name differs only in case", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateChannel(ctx, "w-1", "u-2", "ENG")
			return err
		}, apperrs.ErrConflict},
		{"create a voice channel without a name", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateVoiceChannel(ctx, "w-1", "u-1", "  ")
			return err
		}, apperrs.ErrInvalid},
		{"create a DM without a workspace", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.CreateDM(ctx, "", "u-1", []string{"u-2"})
			return err
		}, apperrs.ErrInvalid},
		{"open a ticket thread without a ticket", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.GetOrCreateTicketThread(ctx, "w-1", "", "u-1")
			return err
		}, apperrs.ErrInvalid},
		{"open a doc thread without a doc", withDocs, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.GetOrCreateDocThread(ctx, "w-1", "", "u-1")
			return err
		}, apperrs.ErrInvalid},
		{"open a doc thread with no doc access wired", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-1")
			return err
		}, apperrs.ErrForbidden},
		{"open a doc thread without docs:thread", readOnly, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-1")
			return err
		}, apperrs.ErrForbidden},
		{"open the thread of a doc they cannot read", noDocs, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-1")
			return err
		}, apperrs.ErrNotFound},
		{"list conversations without a workspace", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.ListConversations(ctx, "", "u-1")
			return err
		}, apperrs.ErrInvalid},
		{"post without a conversation", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.PostMessage(ctx, "", "u-1", "hi")
			return err
		}, apperrs.ErrInvalid},
		{"post a blank body", nil, func(s *Service, c *Conversation, _ *Message) error {
			_, err := s.PostMessage(ctx, c.ID, "u-1", "   ")
			return err
		}, apperrs.ErrInvalid},
		{"post to a missing conversation", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.PostMessage(ctx, "missing", "u-1", "hi")
			return err
		}, apperrs.ErrNotFound},
		{"edit without a message", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.EditMessage(ctx, "", "u-1", "hi")
			return err
		}, apperrs.ErrInvalid},
		{"edit a missing message", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.EditMessage(ctx, "missing", "u-1", "hi")
			return err
		}, apperrs.ErrNotFound},
		{"edit someone else's message", nil, func(s *Service, _ *Conversation, m *Message) error {
			_, err := s.EditMessage(ctx, m.ID, "u-2", "nope")
			return err
		}, apperrs.ErrForbidden},
		{"edit a deleted message", nil, func(s *Service, _ *Conversation, m *Message) error {
			if err := s.DeleteMessage(ctx, m.ID, "u-1"); err != nil {
				return err
			}
			_, err := s.EditMessage(ctx, m.ID, "u-1", "edited")
			return err
		}, apperrs.ErrInvalid},
		{"delete without a message", nil, func(s *Service, _ *Conversation, _ *Message) error { return s.DeleteMessage(ctx, "", "u-1") }, apperrs.ErrInvalid},
		{"delete a missing message", nil, func(s *Service, _ *Conversation, _ *Message) error { return s.DeleteMessage(ctx, "missing", "u-1") }, apperrs.ErrNotFound},
		{"delete someone else's message", nil, func(s *Service, _ *Conversation, m *Message) error { return s.DeleteMessage(ctx, m.ID, "u-2") }, apperrs.ErrForbidden},
		{"mark read without a conversation", nil, func(s *Service, _ *Conversation, _ *Message) error { return s.MarkRead(ctx, "", "u-1") }, apperrs.ErrInvalid},
		{"count unread without a workspace", nil, func(s *Service, _ *Conversation, _ *Message) error {
			_, err := s.UnreadCounts(ctx, "", "u-1")
			return err
		}, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			s := newTestService(repo)
			if tt.svc != nil {
				s = tt.svc(repo)
			}
			c, err := s.CreateChannel(ctx, "w-1", "u-1", "eng")
			require.NoError(t, err)
			m, err := s.PostMessage(ctx, c.ID, "u-1", "hi")
			require.NoError(t, err)
			require.ErrorIs(t, tt.call(s, c, m), tt.want)
		})
	}
}

func TestCreateChannel(t *testing.T) {
	t.Run("creates a channel with its typed case and adds the creator as a participant", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "Engineering")
		require.NoError(t, err)
		assert.Equal(t, "Engineering", c.Name)
		assert.Equal(t, KindChannel, c.Kind)
		assert.True(t, repo.participants[c.ID]["u-1"])
		evts := repo.eventsFor(TopicConversationCreated)
		require.Len(t, evts, 1)
		e, ok := evts[0].Payload.(ConversationCreatedEvent)
		require.True(t, ok)
		assert.Equal(t, c.ID, e.Conversation.ID)
	})
}

func TestCreateVoiceChannel(t *testing.T) {
	t.Run("creates a voice channel with its typed case and adds the creator as a participant", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateVoiceChannel(context.Background(), "w-1", "u-1", " Voice Channel 1 ")
		require.NoError(t, err)
		assert.Equal(t, "Voice Channel 1", c.Name)
		assert.Equal(t, KindVoiceChannel, c.Kind)
		assert.True(t, repo.participants[c.ID]["u-1"])
		evts := repo.eventsFor(TopicConversationCreated)
		require.Len(t, evts, 1)
		e, ok := evts[0].Payload.(ConversationCreatedEvent)
		require.True(t, ok)
		assert.Equal(t, c.ID, e.Conversation.ID)
	})
}

func TestEnsureGeneralChannel(t *testing.T) {
	t.Run("creates #general when missing", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, s.EnsureGeneralChannel(context.Background(), "w-1", "u-1"))
		c, err := repo.GetChannelByName(context.Background(), "w-1", GeneralChannelName)
		require.NoError(t, err)
		assert.Equal(t, "u-1", c.CreatedBy)
	})
	t.Run("is idempotent when #general already exists", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, s.EnsureGeneralChannel(context.Background(), "w-1", "u-1"))
		require.NoError(t, s.EnsureGeneralChannel(context.Background(), "w-1", "u-1"))
		var count int
		for _, c := range repo.conversations {
			if c.WorkspaceID == "w-1" && c.Kind == KindChannel {
				count++
			}
		}
		assert.Equal(t, 1, count)
	})
	t.Run("propagates a non-conflict error", func(t *testing.T) {
		repo := newFakeRepo()
		repo.createConversationErr = errors.New("db down")
		s := newTestService(repo)
		err := s.EnsureGeneralChannel(context.Background(), "w-1", "u-1")
		require.Error(t, err)
		assert.ErrorContains(t, err, "db down")
	})
}

func TestCreateDM(t *testing.T) {
	t.Run("just the creator makes a self-DM (notes to self)", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateDM(context.Background(), "w-1", "u-1", nil)
		require.NoError(t, err)
		assert.Equal(t, KindDM, c.Kind)
		assert.Len(t, repo.participants[c.ID], 1)
		assert.True(t, repo.participants[c.ID]["u-1"])
	})
	t.Run("folds the creator into the participant set and dedupes", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateDM(context.Background(), "w-1", "u-1", []string{"u-2", "u-1", "u-2"})
		require.NoError(t, err)
		assert.Equal(t, KindDM, c.Kind)
		assert.Len(t, repo.participants[c.ID], 2)
		assert.True(t, repo.participants[c.ID]["u-1"])
		assert.True(t, repo.participants[c.ID]["u-2"])
	})
	t.Run("a refused caller's ids cost no more than reading them once", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		s.SetGate(refuseGate{"": {permissions.ChatWrite}})
		sent := make([]string, 100_000) // the most a request's body holds
		for i := range sent {
			sent[i] = fmt.Sprintf("u-%d", i)
		}
		refused := make(chan error, 1)
		go func() {
			_, err := s.CreateDM(context.Background(), "w-1", "u-1", sent)
			refused <- err
		}()
		select {
		case err := <-refused:
			require.ErrorIs(t, err, apperrs.ErrForbidden)
		case <-time.After(5 * time.Second): // milliseconds when each id is looked up, 26 seconds when the list is searched
			t.Fatal("the ids are compared with each other")
		}
	})
}

func TestGetOrCreateTicketThread(t *testing.T) {
	t.Run("creates the thread on first use", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.GetOrCreateTicketThread(context.Background(), "w-1", "t-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, KindTicketThread, c.Kind)
		assert.Equal(t, "t-1", c.TicketID)
		require.Len(t, repo.eventsFor(TopicConversationCreated), 1)
	})
	t.Run("returns the existing thread without creating a second one", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		first, err := s.GetOrCreateTicketThread(context.Background(), "w-1", "t-1", "u-1")
		require.NoError(t, err)
		second, err := s.GetOrCreateTicketThread(context.Background(), "w-1", "t-1", "u-2")
		require.NoError(t, err)
		assert.Equal(t, first.ID, second.ID)
		assert.Len(t, repo.eventsFor(TopicConversationCreated), 1)
	})
}

// racedRepo misses the first thread lookup, as a create that loses a race to another caller does.
type racedRepo struct {
	*fakeRepo
	blind bool
}

func (r *racedRepo) miss() bool {
	was := r.blind
	r.blind = false
	return was
}

func (r *racedRepo) GetTicketThread(ctx context.Context, id string) (*Conversation, error) {
	if r.miss() {
		return nil, apperrs.ErrNotFound
	}
	return r.fakeRepo.GetTicketThread(ctx, id)
}

func (r *racedRepo) GetDocThread(ctx context.Context, id string) (*Conversation, error) {
	if r.miss() {
		return nil, apperrs.ErrNotFound
	}
	return r.fakeRepo.GetDocThread(ctx, id)
}

func (r *racedRepo) GetInterviewThread(ctx context.Context, id string) (*Conversation, error) {
	if r.miss() {
		return nil, apperrs.ErrNotFound
	}
	return r.fakeRepo.GetInterviewThread(ctx, id)
}

func (r *racedRepo) GetStackThread(ctx context.Context, id string) (*Conversation, error) {
	if r.miss() {
		return nil, apperrs.ErrNotFound
	}
	return r.fakeRepo.GetStackThread(ctx, id)
}

func TestGetOrCreateThread_LosingTheCreateRace_ReturnsTheWinnersThread(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		get  func(s *Service) (*Conversation, error)
	}{
		{"ticket", func(s *Service) (*Conversation, error) { return s.GetOrCreateTicketThread(ctx, "w-1", "t-1", "u-2") }},
		{"doc", func(s *Service) (*Conversation, error) { return s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-2") }},
		{"interview", func(s *Service) (*Conversation, error) { return s.GetOrCreateInterviewThread(ctx, "w-1", "p-1", "u-2") }},
		{"stack", func(s *Service) (*Conversation, error) {
			return s.GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", "u-2")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &racedRepo{fakeRepo: newFakeRepo()}
			s := newTestServiceWithDocAccess(repo.fakeRepo, newFakeDocAccess("u-1:doc-1", "u-2:doc-1"))
			winner, err := tt.get(s)
			require.NoError(t, err)

			s.repo = repo
			repo.blind = true
			got, err := tt.get(s)
			require.NoError(t, err)
			assert.Equal(t, winner.ID, got.ID)
			assert.Len(t, repo.eventsFor(TopicConversationCreated), 1)
		})
	}
}

func TestGetOrCreateDocThread(t *testing.T) {
	t.Run("creates the thread on first use", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithDocAccess(repo, newFakeDocAccess("u-1:doc-1"))
		c, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, KindDocThread, c.Kind)
		assert.Equal(t, "doc-1", c.DocID)
		require.Len(t, repo.eventsFor(TopicConversationCreated), 1)
	})
	t.Run("a second doc gets its own thread; one doc never gets two", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithDocAccess(repo, newFakeDocAccess("u-1:doc-1", "u-1:doc-2"))
		first, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "u-1")
		require.NoError(t, err)
		second, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-2", "u-1")
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, second.ID)
		again, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
		require.Len(t, repo.eventsFor(TopicConversationCreated), 2)
	})
}

func TestGetOrCreateInterviewThread(t *testing.T) {
	tests := []struct {
		name                            string
		workspaceID, projectID, creator string
		wantErr                         error
	}{
		{"empty project id is invalid", "w-1", "", "u-1", apperrs.ErrInvalid},
		{"empty workspace id is invalid", "", "p-1", "u-1", apperrs.ErrInvalid},
		{"empty creator is invalid", "w-1", "p-1", "", apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newTestService(newFakeRepo()).GetOrCreateInterviewThread(context.Background(), tt.workspaceID, tt.projectID, tt.creator)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
	t.Run("creates one thread per project and returns it on every later call", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		first, err := s.GetOrCreateInterviewThread(context.Background(), "w-1", "p-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, KindInterviewThread, first.Kind)
		assert.Equal(t, "p-1", first.ProjectID)
		again, err := s.GetOrCreateInterviewThread(context.Background(), "w-1", "p-1", "u-2")
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
		other, err := s.GetOrCreateInterviewThread(context.Background(), "w-1", "p-2", "u-1")
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, other.ID)
		assert.Len(t, repo.eventsFor(TopicConversationCreated), 2)
	})
	t.Run("a create failure other than a conflict surfaces", func(t *testing.T) {
		repo := newFakeRepo()
		repo.createConversationErr = errors.New("disk full")
		_, err := newTestService(repo).GetOrCreateInterviewThread(context.Background(), "w-1", "p-1", "u-1")
		require.ErrorContains(t, err, "disk full")
	})
}

func TestGetOrCreateStackThread(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name                                         string
		workspaceID, projectID, stackID, creatorUser string
	}{
		{"empty stack id is invalid", "w-1", "p-1", "", "u-1"},
		{"empty workspace id is invalid", "", "p-1", "st-1", "u-1"},
		{"empty project id is invalid", "w-1", "", "st-1", "u-1"},
		{"empty creator is invalid", "w-1", "p-1", "st-1", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newTestService(newFakeRepo()).GetOrCreateStackThread(ctx, tt.workspaceID, tt.projectID, tt.stackID, tt.creatorUser)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
	t.Run("creates one thread per stack in the stack's project and returns it on every later call", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		first, err := s.GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, []any{KindStackThread, "p-1", "st-1"}, []any{first.Kind, first.ProjectID, first.StackID})
		again, err := s.GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", "u-2")
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
		other, err := s.GetOrCreateStackThread(ctx, "w-1", "p-1", "st-2", "u-1")
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, other.ID)
		interview, err := s.GetOrCreateInterviewThread(ctx, "w-1", "p-1", "u-1")
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, interview.ID, "a stack thread in a project does not take the project's interview thread")
	})
	t.Run("a create failure other than a conflict surfaces", func(t *testing.T) {
		repo := newFakeRepo()
		repo.createConversationErr = errors.New("disk full")
		_, err := newTestService(repo).GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", "u-1")
		require.ErrorContains(t, err, "disk full")
	})
	t.Run("is read, listed, and started through the stack's project", func(t *testing.T) {
		repo := newFakeRepo()
		thread, err := newTestService(repo).GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", "u-1")
		require.NoError(t, err)
		other, err := newTestService(repo).GetOrCreateStackThread(ctx, "w-1", "p-2", "st-2", "u-1")
		require.NoError(t, err)
		s := newTestService(repo)
		s.SetGate(projectMemoriesGate{})
		s.threads = projectMemoriesGate{}
		actor := identity.WithActor(ctx, identity.Actor{ID: "u-2"})

		_, err = s.GetConversation(actor, thread.ID)
		require.NoError(t, err)
		_, err = s.GetConversation(actor, other.ID)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		_, err = s.GetOrCreateStackThread(actor, "w-1", "p-3", "st-3", "u-2")
		require.ErrorIs(t, err, apperrs.ErrForbidden, "starting one takes the project's stacks:read too")
		got, err := s.ExistingThread(actor, KindStackThread, "st-1", "u-2")
		require.NoError(t, err)
		assert.Equal(t, thread.ID, got.ID)
	})
}

// projectMemoriesGate holds memories:read only on project p-1, never workspace-wide, as Project access does.
type projectMemoriesGate struct{}

func (projectMemoriesGate) Require(_ context.Context, _ string, action permissions.Action) error {
	if action == permissions.MemoriesRead {
		return apperrs.ErrForbidden
	}
	return nil
}

func (projectMemoriesGate) RequireTickets(context.Context, []string, permissions.Action) (map[string]bool, error) {
	return map[string]bool{}, nil
}

func (projectMemoriesGate) TicketProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (projectMemoriesGate) RequireProject(_ context.Context, projectID string, _ permissions.Action) error {
	if projectID != "p-1" {
		return apperrs.ErrForbidden
	}
	return nil
}

func (projectMemoriesGate) RequireTicket(context.Context, string, permissions.Action) error {
	return nil
}

func TestInterviewThread_IsReadThroughItsProjectsMemories(t *testing.T) {
	repo := newFakeRepo()
	thread, err := newTestService(repo).GetOrCreateInterviewThread(context.Background(), "w-1", "p-1", "u-1")
	require.NoError(t, err)
	other, err := newTestService(repo).GetOrCreateInterviewThread(context.Background(), "w-1", "p-2", "u-1")
	require.NoError(t, err)
	s := newTestService(repo)
	s.SetGate(projectMemoriesGate{})
	s.threads = projectMemoriesGate{}
	ctx := identity.WithActor(context.Background(), identity.Actor{ID: "u-2"})

	_, err = s.GetConversation(ctx, thread.ID)
	require.NoError(t, err)
	_, err = s.GetConversation(ctx, other.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.GetOrCreateInterviewThread(ctx, "w-1", "p-3", "u-2")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "starting one takes the project's memories:read too")
}

func TestExistingThread(t *testing.T) {
	repo := newFakeRepo()
	docAccess := newFakeDocAccess("u-1:doc-1", "u-1:doc-2", "u-2:doc-1")
	docAccess.denied = map[string]bool{"u-2:doc-1:" + string(permissions.DocsThread): true}
	s := newTestServiceWithDocAccess(repo, docAccess)
	ctx := context.Background()
	doc, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-1")
	require.NoError(t, err)
	ticket, err := s.GetOrCreateTicketThread(ctx, "w-1", "t-1", "u-1")
	require.NoError(t, err)
	interview, err := s.GetOrCreateInterviewThread(ctx, "w-1", "p-1", "u-1")
	require.NoError(t, err)

	tests := []struct {
		name    string
		kind    Kind
		target  string
		caller  string
		want    string
		wantErr error
	}{
		{"blank target", KindTicketThread, " ", "u-1", "", apperrs.ErrInvalid},
		{"a kind that is not a thread", KindChannel, "c-1", "u-1", "", apperrs.ErrInvalid},
		{"a doc thread without docs:thread", KindDocThread, "doc-1", "u-2", "", apperrs.ErrForbidden},
		{"the thread of a doc they cannot read", KindDocThread, "doc-1", "u-3", "", apperrs.ErrNotFound},
		{"no thread yet is not found and creates none", KindDocThread, "doc-2", "u-1", "", apperrs.ErrNotFound},
		{"a doc thread", KindDocThread, "doc-1", "u-1", doc.ID, nil},
		{"a ticket thread", KindTicketThread, "t-1", "u-2", ticket.ID, nil},
		{"an interview thread", KindInterviewThread, "p-1", "u-2", interview.ID, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := s.ExistingThread(ctx, tt.kind, tt.target, tt.caller)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, c.ID)
		})
	}
	assert.Len(t, repo.eventsFor(TopicConversationCreated), 3, "a lookup never creates a thread")
}

func TestListMessages_AHugeLimitReadsTheSharedMax(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	for i := range paging.MaxLimit + 1 {
		id := fmt.Sprintf("m-%03d", i)
		repo.messages[id] = &Message{ID: id, ConversationID: c.ID, AuthorID: "u-1", Body: "hi", CreatedAt: time.Unix(int64(1000+i), 0)}
	}
	ms, err := s.ListMessages(context.Background(), c.ID, "u-1", 1_000_000)
	require.NoError(t, err)
	assert.Len(t, ms, paging.MaxLimit)
}

func TestListMessages_DocThread(t *testing.T) {
	t.Run("a caller without docs:thread is forbidden, not an empty list", func(t *testing.T) {
		repo := newFakeRepo()
		docAccess := newFakeDocAccess("owner:doc-1", "other-user:doc-1")
		docAccess.denied = map[string]bool{"other-user:doc-1:" + string(permissions.DocsThread): true}
		s := newTestServiceWithDocAccess(repo, docAccess)
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)
		_, err = s.ListMessages(context.Background(), thread.ID, "other-user", 50)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrForbidden))
		_, err = s.ListMessages(context.Background(), thread.ID, "stranger", 50)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "a doc they cannot read")
	})
	t.Run("a caller with docs:thread reads the messages", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithDocAccess(repo, newFakeDocAccess("owner:doc-1"))
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)
		ms, err := s.ListMessages(context.Background(), thread.ID, "owner", 50)
		require.NoError(t, err)
		assert.Empty(t, ms)
	})
	t.Run("a non-doc-thread conversation is untouched by the gate", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		_, err = s.ListMessages(context.Background(), c.ID, "anyone", 50)
		require.NoError(t, err)
	})
}

func TestPostMessage_DocThread(t *testing.T) {
	t.Run("a caller without docs:thread is forbidden", func(t *testing.T) {
		repo := newFakeRepo()
		access := newFakeDocAccess("owner:doc-1", "other-user:doc-1")
		access.denied = map[string]bool{"other-user:doc-1:" + string(permissions.DocsThread): true}
		s := newTestServiceWithDocAccess(repo, access)
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)
		_, err = s.PostMessage(context.Background(), thread.ID, "other-user", "hi")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrForbidden))
	})
	t.Run("a caller with docs:thread posts", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithDocAccess(repo, newFakeDocAccess("owner:doc-1"))
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)
		m, err := s.PostMessage(context.Background(), thread.ID, "owner", "hi")
		require.NoError(t, err)
		assert.Equal(t, "hi", m.Body)
	})
}

func TestListConversations(t *testing.T) {
	t.Run("returns channels plus the user's own DMs", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		_, err := s.CreateChannel(context.Background(), "w-1", "u-1", "general")
		require.NoError(t, err)
		dm, err := s.CreateDM(context.Background(), "w-1", "u-1", []string{"u-2"})
		require.NoError(t, err)
		_, err = s.CreateDM(context.Background(), "w-1", "u-3", []string{"u-4"})
		require.NoError(t, err)

		got, err := s.ListConversations(context.Background(), "w-1", "u-1")
		require.NoError(t, err)
		require.Len(t, got, 2)
		var ids []string
		for _, c := range got {
			ids = append(ids, c.ID)
		}
		assert.Contains(t, ids, dm.ID)
	})
	t.Run("filters out doc threads the caller lacks docs:thread on", func(t *testing.T) {
		repo := newFakeRepo()
		access := newFakeDocAccess("owner:doc-1")
		s := newTestServiceWithDocAccess(repo, access)
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)

		got, err := s.ListConversations(context.Background(), "w-1", "owner")
		require.NoError(t, err)
		var ids []string
		for _, c := range got {
			ids = append(ids, c.ID)
		}
		assert.Contains(t, ids, thread.ID, "owner holds docs:thread and sees it")

		got, err = s.ListConversations(context.Background(), "w-1", "other-user")
		require.NoError(t, err)
		ids = nil
		for _, c := range got {
			ids = append(ids, c.ID)
		}
		assert.NotContains(t, ids, thread.ID, "other-user lacks docs:thread and never sees it")
	})
}

func TestPostMessage(t *testing.T) {
	t.Run("posts and parses mentions, enqueueing chat.message.created", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		m, err := s.PostMessage(context.Background(), c.ID, "u-1", "hey @oscar and @Agent")
		require.NoError(t, err)
		assert.Equal(t, c.ID, m.ConversationID)
		assert.Len(t, m.Mentions, 2)
		evts := repo.eventsFor(TopicMessageCreated)
		require.Len(t, evts, 1)
		assert.Equal(t, "w-1", evts[0].Payload.(MessageCreatedEvent).WorkspaceID, "the frame names its workspace for the unread counts")
		assert.False(t, evts[0].Payload.(MessageCreatedEvent).Queue, "a plain post steers into the Agent's turn under way")
	})
	t.Run("a queued post says so on chat.message.created", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		_, err = s.PostMessageFor(t.Context(), c.ID, "u-1", "@Agent after that", AgentTurn{Queue: true})
		require.NoError(t, err)
		evts := repo.eventsFor(TopicMessageCreated)
		require.Len(t, evts, 1)
		assert.True(t, evts[0].Payload.(MessageCreatedEvent).Queue)
	})
	t.Run("a steer's post starts no second @Agent turn of its author's", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		m, err := s.PostMessageFor(t.Context(), c.ID, "u-1", "@Agent use the staging database, @alice knows", AgentTurn{None: true})
		require.NoError(t, err)
		assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "alice"}}, m.Mentions, "people are still told")
	})
}

func TestEditMessage(t *testing.T) {
	setup := func(t *testing.T) (*fakeRepo, *Service, *Conversation) {
		t.Helper()
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		return repo, s, c
	}
	t.Run("updates the body, re-parses mentions, and stamps edited_at", func(t *testing.T) {
		repo, s, c := setup(t)
		m, err := s.PostMessage(context.Background(), c.ID, "u-1", "hi")
		require.NoError(t, err)
		got, err := s.EditMessage(context.Background(), m.ID, "u-1", "hi @oscar")
		require.NoError(t, err)
		assert.Equal(t, "hi @oscar", got.Body)
		assert.Len(t, got.Mentions, 1)
		require.NotNil(t, got.EditedAt)
		require.Len(t, repo.eventsFor(TopicMessageUpdated), 1)
	})
}

func TestReact(t *testing.T) {
	setup := func(t *testing.T) (*fakeRepo, *Service, *Message) {
		t.Helper()
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
		require.NoError(t, err)
		m, err := s.PostMessage(t.Context(), c.ID, "u-1", "hi")
		require.NoError(t, err)
		return repo, s, m
	}
	refusals := []struct {
		name    string
		message func(m *Message) string
		caller  string
		emoji   string
		want    error
	}{
		{"empty message id", func(*Message) string { return "" }, "u-2", "👍", apperrs.ErrInvalid},
		{"empty caller", func(m *Message) string { return m.ID }, "", "👍", apperrs.ErrInvalid},
		{"blank emoji", func(m *Message) string { return m.ID }, "u-2", " ", apperrs.ErrInvalid},
		{"text with a space", func(m *Message) string { return m.ID }, "u-2", "thumbs up", apperrs.ErrInvalid},
		{"oversized emoji", func(m *Message) string { return m.ID }, "u-2", strings.Repeat("👍", 17), apperrs.ErrInvalid},
		{"missing message", func(*Message) string { return "missing" }, "u-2", "👍", apperrs.ErrNotFound},
		{"someone outside the DM", func(m *Message) string { return m.ID }, "u-3", "👍", apperrs.ErrNotFound},
	}
	for _, tt := range refusals {
		t.Run(tt.name+" is refused", func(t *testing.T) {
			repo, s, m := setup(t)
			_, err := s.React(t.Context(), tt.message(m), tt.caller, tt.emoji, true)
			require.ErrorIs(t, err, tt.want)
			assert.Empty(t, repo.eventsFor(TopicMessageReactionsChanged))
		})
	}
	t.Run("a deleted message takes no reaction", func(t *testing.T) {
		_, s, m := setup(t)
		require.NoError(t, s.DeleteMessage(t.Context(), m.ID, "u-1"))
		_, err := s.React(t.Context(), m.ID, "u-2", "👍", true)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("adds once, removes, and publishes only real changes as members-only deltas", func(t *testing.T) {
		repo, s, m := setup(t)
		got, err := s.React(t.Context(), m.ID, "u-2", "👍", true)
		require.NoError(t, err)
		assert.Equal(t, []Reaction{{Emoji: "👍", UserIDs: []string{"u-2"}}}, got.Reactions)
		_, err = s.React(t.Context(), m.ID, "u-2", "👍", true)
		require.NoError(t, err)
		got, err = s.React(t.Context(), m.ID, "u-2", "👍", false)
		require.NoError(t, err)
		assert.Empty(t, got.Reactions)
		evts := repo.eventsFor(TopicMessageReactionsChanged)
		require.Len(t, evts, 2)
		assert.Equal(t, MessageReactionsChangedEvent{ConversationID: m.ConversationID, MessageID: m.ID, UserID: "u-2", Emoji: "👍", Reacted: true, MembersOnly: true}, evts[0].Payload)
		assert.False(t, evts[1].Payload.(MessageReactionsChangedEvent).Reacted)
	})
}

func TestDeleteMessage(t *testing.T) {
	t.Run("deleting twice is a no-op", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		m, err := s.PostMessage(context.Background(), c.ID, "u-1", "hi")
		require.NoError(t, err)
		require.NoError(t, s.DeleteMessage(context.Background(), m.ID, "u-1"))
		require.NoError(t, s.DeleteMessage(context.Background(), m.ID, "u-1"))
		require.Len(t, repo.eventsFor(TopicMessageDeleted), 1)
	})
	t.Run("soft-deletes and enqueues chat.message.deleted", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)
		m, err := s.PostMessage(context.Background(), c.ID, "u-1", "hi")
		require.NoError(t, err)
		require.NoError(t, s.DeleteMessage(context.Background(), m.ID, "u-1"))
		stored := repo.messages[m.ID]
		assert.Empty(t, stored.Body)
		assert.NotNil(t, stored.DeletedAt)
		evts := repo.eventsFor(TopicMessageDeleted)
		require.Len(t, evts, 1)
		e, ok := evts[0].Payload.(MessageDeletedEvent)
		require.True(t, ok)
		assert.Equal(t, m.ID, e.MessageID)
		assert.Equal(t, "w-1", e.WorkspaceID)
	})
}

type fakePublisher struct{ sent []any }

func (f *fakePublisher) Publish(_ context.Context, topic string, payload any) error {
	f.sent = append(f.sent, topic, payload)
	return nil
}

func TestMarkRead_TellsTheReadersOtherAppsAndARefusedOneNobody(t *testing.T) {
	s, bus := newTestService(newFakeRepo()), &fakePublisher{}
	s.SetBus(bus)
	dm, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	require.ErrorIs(t, s.MarkRead(identity.WithActor(t.Context(), identity.Actor{ID: "u-3"}), dm.ID, "u-3"), apperrs.ErrNotFound)
	require.Empty(t, bus.sent)
	require.NoError(t, s.MarkRead(identity.WithActor(t.Context(), identity.Actor{ID: "u-2"}), dm.ID, "u-2"))
	assert.Equal(t, []any{TopicConversationRead, ConversationReadEvent{UserID: "u-2", ConversationID: dm.ID, MembersOnly: true}}, bus.sent)
}

func TestGetConversation_DMOutsideItsWorkspace_IsReadByItsParticipantsAlone(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	dm, err := s.CreateDM(context.Background(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	s.SetGate(refuseGate{"u-2": {permissions.Member}, "u-3": {permissions.Member}})

	tests := []struct {
		name    string
		userID  string
		wantErr error
	}{
		{"a participant who left the workspace it started in", "u-2", nil},
		{"someone outside the DM", "u-3", apperrs.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := identity.WithActor(context.Background(), identity.Actor{ID: tt.userID})
			_, err := s.GetConversation(ctx, dm.ID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			_, err = s.PostMessage(ctx, dm.ID, tt.userID, "still here")
			require.NoError(t, err)
		})
	}
}

func TestListMessagesSince(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	_, err = s.PostMessage(context.Background(), c.ID, "u-1", "before")
	require.NoError(t, err)
	cutoff := fixedNow
	s.now = func() time.Time { return fixedNow.Add(time.Minute) }
	after, err := s.PostMessage(context.Background(), c.ID, "u-1", "after")
	require.NoError(t, err)

	got, err := s.ListMessagesSince(context.Background(), c.ID, cutoff)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, after.ID, got[0].ID)
}

func TestAgentThreadAndSyncTracking(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
	require.NoError(t, err)

	require.NoError(t, s.SetAgentThread(context.Background(), c.ID, "thread-1"))
	assert.Equal(t, "thread-1", repo.conversations[c.ID].AgentThreadID)

	syncedAt := fixedNow.Add(time.Hour)
	require.NoError(t, s.MarkAgentSynced(context.Background(), c.ID, syncedAt, nil))
	assert.True(t, repo.conversations[c.ID].AgentSyncedAt.Equal(syncedAt))

	require.Error(t, s.SetAgentThread(context.Background(), "", "thread-1"))
}

func TestPostAgentAndSystemMessages(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
	require.NoError(t, err)

	agentMsg, err := s.PostAgentMessage(context.Background(), c.ID, "u-1", "here's the reply", nil)
	require.NoError(t, err)
	assert.Equal(t, AuthorAgent, agentMsg.AuthorKind)
	assert.Equal(t, "u-1", agentMsg.AuthorID)
	assert.Nil(t, agentMsg.Handoffs, "a reply that handed nothing off stores none")

	sysMsg, err := s.PostSystemMessage(context.Background(), c.ID, "u-1", "connect T3 Code in settings")
	require.NoError(t, err)
	assert.Equal(t, AuthorSystem, sysMsg.AuthorKind)

	userMsg, err := s.PostMessage(context.Background(), c.ID, "u-1", "hi")
	require.NoError(t, err)
	assert.Equal(t, AuthorUser, userMsg.AuthorKind)
}

// fullHandoffs is the most a turn hands over: 20 hand-offs replying reply, of 200 steps of 2 KiB detail, step j at minute j.
func fullHandoffs(reply string) []harness.Handoff {
	hs := make([]harness.Handoff, 20)
	for i := range hs {
		hs[i] = harness.Handoff{ID: fmt.Sprintf("task-%d", i), Driver: "claudeAgent", Model: "claude-opus-5-5", Title: "Audit",
			Prompt: "Audit the handlers.", State: harness.HandoffDone, Reply: reply}
		for j := range 200 {
			hs[i].Steps = append(hs[i].Steps, harness.Activity{Kind: harness.ActivityToolResult, CallID: fmt.Sprintf("c-%d", j), Tool: "Shell",
				Summary: "go test ./...", Detail: strings.Repeat("x", 2<<10), At: fixedNow.Add(time.Duration(j) * time.Minute)})
		}
	}
	return hs
}

func TestPostAgentMessage_Handoffs_StoredWithTheReplyAndCutToTheirNewestSteps(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)

	m, err := s.PostAgentMessage(t.Context(), c.ID, "u-1", "Done.", fullHandoffs("Three issues."))
	require.NoError(t, err)

	stored := repo.messages[m.ID].Handoffs
	raw, err := json.Marshal(stored)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), 256<<10)
	require.Len(t, stored, 20, "every hand-off stays, with its reply")
	oldestKept := stored[0].Steps[0].At
	for _, h := range stored {
		assert.Equal(t, "Three issues.", h.Reply)
		require.NotEmpty(t, h.Steps)
		assert.Equal(t, "c-199", h.Steps[len(h.Steps)-1].CallID, "the newest steps stay")
		assert.False(t, h.Steps[0].At.Before(oldestKept.Add(-time.Minute)), "the oldest steps go first, across hand-offs")
	}
	assert.Less(t, len(stored[0].Steps), 200)
	created := repo.events[len(repo.events)-1].Payload.(MessageCreatedEvent)
	assert.Equal(t, stored, created.Message.Handoffs, "chat.message.created carries what the reply stores")
}

func TestPostHarnessMessage_RelaysOnceAsTheUsersOwnAtTheTimeWritten(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	other, err := s.CreateChannel(t.Context(), "w-1", "u-1", "ops")
	require.NoError(t, err)
	written := time.Date(2026, 10, 5, 14, 0, 0, 0, time.UTC)
	events := len(repo.events)

	require.NoError(t, s.PostHarnessMessage(t.Context(), c.ID, "u-1", "  ask @Agent and @oscar  ", "T3", "item-1", written))
	require.NoError(t, s.PostHarnessMessage(t.Context(), c.ID, "u-1", "ask @Agent and @oscar", "T3", "item-1", written.Add(time.Hour)))
	require.NoError(t, s.PostHarnessMessage(t.Context(), other.ID, "u-1", "same item, other thread", "T3", "item-1", written))

	var relayed []*Message
	for _, m := range repo.messages {
		if m.ConversationID == c.ID && m.Via != "" {
			relayed = append(relayed, m)
		}
	}
	require.Len(t, relayed, 1, "relaying the same harness message again changes nothing")
	m := relayed[0]
	assert.Equal(t, "ask @Agent and @oscar", m.Body)
	assert.Equal(t, AuthorUser, m.AuthorKind)
	assert.Equal(t, "T3", m.Via)
	assert.Equal(t, written, m.CreatedAt, "it sits in the thread when it was written, not when it was relayed")
	assert.Empty(t, m.Mentions, "an @Agent written in the harness already reached it and must not start a second turn")
	assert.Len(t, repo.events, events+2, "one chat.message.created per thread it landed in")
}

func TestConversationByAgentThread_FindsItAndKeepsWhatWasSeen(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	require.NoError(t, s.SetAgentThread(t.Context(), c.ID, "th-1"))
	require.NoError(t, s.MarkAgentSeen(t.Context(), c.ID, "run-2"))

	got, err := s.ConversationByAgentThread(t.Context(), " th-1 ")
	require.NoError(t, err)
	assert.Equal(t, c.ID, got.ID)
	assert.Equal(t, "run-2", got.AgentSeen)

	_, err = s.ConversationByAgentThread(t.Context(), "th-9")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.ConversationByAgentThread(t.Context(), " ")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.ErrorIs(t, s.MarkAgentSeen(t.Context(), "", "run-2"), apperrs.ErrInvalid)
	require.ErrorIs(t, s.MarkAgentSeen(t.Context(), "missing", "run-2"), apperrs.ErrNotFound)
}

// TestPostBotMessage_StoresTheBotAndWhatItShowed: the bot is the author, its name and avatar are kept on the message,
// embeds alone make a post, only the handles the sender allowed become mentions, and an @Agent never does.
func TestPostBotMessage_StoresTheBotAndWhatItShowed(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	dm, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)

	m, err := s.PostBotMessage(t.Context(), BotPost{
		ConversationID: dm.ID, BotID: "b-ci", Name: " GitHub ", AvatarURL: "https://example.com/gh.png",
		Body: " @Alice and @bob, ask @Agent ", Mentions: []string{"alice", "Agent"}, Audit: "POST /api/botwebhooks/b-ci",
	})
	require.NoError(t, err)
	stored := repo.messages[m.ID]
	assert.Equal(t, AuthorBot, stored.AuthorKind)
	assert.Equal(t, "b-ci", stored.AuthorID)
	assert.Equal(t, "GitHub", stored.AuthorName)
	assert.Equal(t, "https://example.com/gh.png", stored.AuthorAvatarURL)
	assert.Equal(t, "@Alice and @bob, ask @Agent", stored.Body)
	assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "Alice"}}, stored.Mentions, "bob was not allowed and the Agent never is")
	assert.Equal(t, fixedNow, m.CreatedAt)
	assert.Equal(t, []string{"POST /api/botwebhooks/b-ci"}, repo.audits)
	created := repo.events[len(repo.events)-2].Payload.(MessageCreatedEvent)
	assert.True(t, created.MembersOnly, "a DM's bot message never reaches integrations")
	posted := repo.events[len(repo.events)-1].Payload.(BotMessagePostedEvent)
	assert.True(t, posted.MembersOnly, "nor does its bot event")

	m, err = s.PostBotMessage(t.Context(), BotPost{ConversationID: dm.ID, BotID: "b-ci", Name: "GitHub", Embeds: json.RawMessage(`[{"title":"build passed"}]`)})
	require.NoError(t, err)
	assert.JSONEq(t, `[{"title":"build passed"}]`, string(repo.messages[m.ID].Embeds))
}

// TestPostBotMessage_OnlyAMailedPostReadsAsMail: mail is decided by the post's kind, so a webhook bot named email that a
// sender renamed is still a webhook post, which automations follow, and a mailed post is one they never hear.
func TestPostBotMessage_OnlyAMailedPostReadsAsMail(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)

	named, err := s.PostBotMessage(t.Context(), BotPost{ConversationID: c.ID, BotID: "b-1", CreatorID: "u-1", Name: "GitHub", Body: "hi", Via: ViaEmail})
	require.NoError(t, err)
	assert.NotEqual(t, ViaEmail, repo.messages[named.ID].Via)
	assert.IsType(t, BotMessagePostedEvent{}, repo.events[len(repo.events)-1].Payload, "automations follow a webhook post")

	mailed, err := s.PostBotMessage(t.Context(), BotPost{ConversationID: c.ID, BotID: "b-2", CreatorID: "u-1", Name: "alice@example.com", Body: "hi", Mailed: true})
	require.NoError(t, err)
	assert.Equal(t, ViaEmail, repo.messages[mailed.ID].Via)
	assert.IsType(t, MessageCreatedEvent{}, repo.events[len(repo.events)-1].Payload, "no automation hears a mailed post")
}

func TestPostBotMessage_MissingParts_IsInvalid(t *testing.T) {
	s := newTestService(newFakeRepo())
	for name, p := range map[string]BotPost{
		"no conversation":       {BotID: "b-ci", Name: "CI", Body: "hi"},
		"no bot":                {ConversationID: "conv-1", BotID: " ", Name: "CI", Body: "hi"},
		"no name":               {ConversationID: "conv-1", BotID: "b-ci", Name: " ", Body: "hi"},
		"no content, no embeds": {ConversationID: "conv-1", BotID: "b-ci", Name: "CI", Body: " "},
	} {
		_, err := s.PostBotMessage(t.Context(), p)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err := s.PostBotMessage(t.Context(), BotPost{ConversationID: "missing", BotID: "b-ci", Name: "CI", Body: "hi"})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPostHarnessMessage_EmptyBody_IsRefused(t *testing.T) {
	s := newTestService(newFakeRepo())
	err := s.PostHarnessMessage(t.Context(), "conv-1", "u-1", "  ", "T3", "item-1", time.Now())
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestPostHarnessMessage_StoreFails_ReturnsTheError(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	repo.createMessageErr = errors.New("disk full")
	err = s.PostHarnessMessage(t.Context(), c.ID, "u-1", "hi", "T3", "item-1", time.Now())
	require.ErrorContains(t, err, "disk full")
}

func TestPostAgentMessage_HandoffsWithLongReplies_CutTheLongestRepliesOnceNoStepIsLeft(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	// Each line's '<' and newline take more bytes as JSON than as text.
	long := strings.Repeat("if a < b { return a }\n", 1<<10)
	hs := fullHandoffs(long)
	hs[0].Reply = "Three issues."

	m, err := s.PostAgentMessage(t.Context(), c.ID, "u-1", "Done.", hs)
	require.NoError(t, err)

	stored := repo.messages[m.ID].Handoffs
	raw, err := json.Marshal(stored)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), 256<<10)
	require.Len(t, stored, 20, "every hand-off stays")
	assert.Equal(t, "Three issues.", stored[0].Reply, "a short reply stays whole")
	for _, h := range stored {
		assert.Empty(t, h.Steps, "every step goes before a reply is cut")
	}
	for _, h := range stored[1:] {
		assert.NotEmpty(t, h.Reply)
		assert.Less(t, len(h.Reply), len(long))
		assert.True(t, strings.HasPrefix(long, h.Reply), "a cut reply keeps its start")
	}
}

func TestUnreadCounts(t *testing.T) {
	t.Run("counts messages since the read cursor, excluding own and deleted messages", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(context.Background(), "w-1", "u-1", "eng")
		require.NoError(t, err)

		_, err = s.PostMessage(context.Background(), c.ID, "u-2", "first")
		require.NoError(t, err)
		require.NoError(t, s.MarkRead(context.Background(), c.ID, "u-1"))

		s.now = func() time.Time { return fixedNow.Add(time.Minute) }
		_, err = s.PostMessage(context.Background(), c.ID, "u-2", "second")
		require.NoError(t, err)
		_, err = s.PostMessage(context.Background(), c.ID, "u-1", "own message, should not count")
		require.NoError(t, err)
		toDelete, err := s.PostMessage(context.Background(), c.ID, "u-2", "will be deleted")
		require.NoError(t, err)
		require.NoError(t, s.DeleteMessage(context.Background(), toDelete.ID, "u-2"))

		counts, err := s.UnreadCounts(context.Background(), "w-1", "u-1")
		require.NoError(t, err)
		assert.Equal(t, 1, counts[c.ID])
	})
	t.Run("omits a doc thread the caller lacks docs:thread on", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithDocAccess(repo, newFakeDocAccess("owner:doc-1"))
		thread, err := s.GetOrCreateDocThread(context.Background(), "w-1", "doc-1", "owner")
		require.NoError(t, err)
		require.NoError(t, repo.CreateMessage(context.Background(), &Message{ID: "m-1", ConversationID: thread.ID, AuthorID: "someone", Body: "hi", CreatedAt: fixedNow}))

		ownerCounts, err := s.UnreadCounts(context.Background(), "w-1", "owner")
		require.NoError(t, err)
		assert.Contains(t, ownerCounts, thread.ID)

		otherCounts, err := s.UnreadCounts(context.Background(), "w-1", "other-user")
		require.NoError(t, err)
		assert.NotContains(t, otherCounts, thread.ID)
	})
}

func TestRenameChannel(t *testing.T) {
	ctx := context.Background()
	t.Run("an empty name is invalid", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(ctx, "w-1", "u-1", "eng")
		require.NoError(t, err)
		_, err = s.RenameChannel(ctx, c.ID, "  ")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("takes the name rules create does", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateVoiceChannel(ctx, "w-1", "u-1", "huddle")
		require.NoError(t, err)
		renamed, err := s.RenameChannel(ctx, c.ID, "  War Room ")
		require.NoError(t, err)
		assert.Equal(t, "War Room", renamed.Name, "trimmed and kept as typed")
		assert.Equal(t, KindVoiceChannel, renamed.Kind)
	})
	t.Run("the name it already has changes nothing and publishes nothing", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateChannel(ctx, "w-1", "u-1", "eng")
		require.NoError(t, err)
		_, err = s.RenameChannel(ctx, c.ID, " eng ")
		require.NoError(t, err)
		assert.Empty(t, repo.eventsFor(TopicConversationUpdated))
	})
	t.Run("the workspace's #general can be renamed", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, s.EnsureGeneralChannel(ctx, "w-1", "u-1"))
		general, err := repo.GetChannelByName(ctx, "w-1", GeneralChannelName)
		require.NoError(t, err)
		renamed, err := s.RenameChannel(ctx, general.ID, "lobby")
		require.NoError(t, err)
		assert.Equal(t, "lobby", renamed.Name)
		assert.True(t, renamed.General)
	})
}

func TestDeleteChannel(t *testing.T) {
	ctx := context.Background()
	t.Run("the workspace's #general is never deleted, even once renamed", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, s.EnsureGeneralChannel(ctx, "w-1", "u-1"))
		general, err := repo.GetChannelByName(ctx, "w-1", GeneralChannelName)
		require.NoError(t, err)
		_, err = s.RenameChannel(ctx, general.ID, "lobby")
		require.NoError(t, err)

		_, err = s.DeleteChannel(ctx, general.ID)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		_, err = repo.GetConversation(ctx, general.ID)
		require.NoError(t, err, "#general is still there")
		assert.Empty(t, repo.eventsFor(TopicConversationDeleted))
	})
	t.Run("a channel named general that is not the workspace's own can go", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		c, err := s.CreateVoiceChannel(ctx, "w-1", "u-1", "general")
		require.NoError(t, err)
		_, err = s.DeleteChannel(ctx, c.ID)
		require.NoError(t, err)
	})
}

func TestManageChannel_OnlyChannelsAndVoiceChannels(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	s := newTestServiceWithDocAccess(repo, newFakeDocAccess("u-1:doc-1"))
	dm, err := s.CreateDM(ctx, "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	ticket, err := s.GetOrCreateTicketThread(ctx, "w-1", "ticket-1", "u-1")
	require.NoError(t, err)
	doc, err := s.GetOrCreateDocThread(ctx, "w-1", "doc-1", "u-1")
	require.NoError(t, err)
	interview, err := s.GetOrCreateInterviewThread(ctx, "w-1", "project-1", "u-1")
	require.NoError(t, err)

	for _, c := range []*Conversation{dm, ticket, interview} {
		t.Run(string(c.Kind), func(t *testing.T) {
			_, err := s.RenameChannel(ctx, c.ID, "renamed")
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			_, err = s.DeleteChannel(ctx, c.ID)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			_, err = repo.GetConversation(ctx, c.ID)
			require.NoError(t, err)
		})
	}
	t.Run("doc_thread, by someone who may see it", func(t *testing.T) {
		userCtx := identity.WithActor(ctx, identity.Actor{ID: "u-1"})
		_, err := s.DeleteChannel(userCtx, doc.ID)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
}

// TestPostExternalMessage_KeepsWhenItWasWrittenThere: an imported comment keeps its original time; a live one is now.
func TestPostExternalMessage_KeepsWhenItWasWrittenThere(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	dm, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	at := fixedNow.Add(-48 * time.Hour)

	old, err := s.PostExternalMessage(t.Context(), ExternalPost{ID: "m-old", ConversationID: dm.ID, AuthorID: "github:alice", Name: "alice", Body: "seen", Via: "github", At: at})
	require.NoError(t, err)
	assert.Equal(t, at, repo.messages[old.ID].CreatedAt)
	live, err := s.PostExternalMessage(t.Context(), ExternalPost{ID: "m-live", ConversationID: dm.ID, AuthorID: "github:alice", Name: "alice", Body: "again", Via: "github"})
	require.NoError(t, err)
	assert.Equal(t, fixedNow, repo.messages[live.ID].CreatedAt)
	// An export's ts is anyone's text: a time JSON cannot carry would fail every read of the channel.
	far, err := s.PostExternalMessage(t.Context(), ExternalPost{ID: "m-far", ConversationID: dm.ID, AuthorID: "slack:x", Name: "x", Body: "far", Via: "slack", At: time.Unix(99999999999999999, 0)})
	require.NoError(t, err)
	assert.Equal(t, fixedNow, repo.messages[far.ID].CreatedAt)
	_, err = json.Marshal(far)
	require.NoError(t, err)
}

// TestQuestionAsker_NoRequestIdNamesNobody: the answer route asks whom a question was for; without an id it names nobody
// rather than whichever card comes first.
func TestQuestionAsker_NoRequestIdNamesNobody(t *testing.T) {
	s := newTestService(newFakeRepo())
	_, err := s.QuestionAsker(t.Context(), "conv-1", " ")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.QuestionAsker(t.Context(), "conv-1", "req-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// Asks live on the real database (ask_sqlite_test.go); the fake holds none.
func (f *fakeRepo) DecideAsk(context.Context, string, string, time.Time, func(*Message) eventbus.OutboxEvent, *Message, ...eventbus.OutboxEvent) (*Message, error) {
	return nil, apperrs.ErrConflict
}

func (f *fakeRepo) FailAsk(context.Context, string, time.Time, func(*Message) eventbus.OutboxEvent) (bool, error) {
	return false, nil
}

func (f *fakeRepo) ListAcceptedAsks(context.Context) ([]string, error) { return nil, nil }

func (f *fakeRepo) CreateAgentReply(ctx context.Context, m *Message, _ string, _, created func(*Message) eventbus.OutboxEvent) error {
	return f.CreateMessage(ctx, m, created(m))
}

func (f *fakeRepo) CountOpenAsks(context.Context, string, string, string, time.Time) (int, error) {
	return 0, nil
}

func (f *fakeRepo) CountAsksSince(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}
