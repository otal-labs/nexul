package chat

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Service is the chat use-case layer (ADR 0019); mutations enqueue events via the transactional outbox.
type Service struct {
	repo      Repo
	docAccess DocAccess
	review    ReviewFolders
	gate      Gate
	threads   ThreadGate
	standing  Standing
	members   Membership
	noteLive  NoteLive
	askCaps   AskCaps
	tickets   TicketRefs
	prs       PullRequests
	bus       Publisher
	now       func() time.Time
	// A turn per set of people while their direct message is looked up and started.
	startingDMs turns.Turns
}

// Publisher sends an event that is not stored: one lost in a restart costs a badge, not a record.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// SetBus wires where a read is announced; without it a person's other tabs keep their badge until they read again.
func (s *Service) SetBus(b Publisher) { s.bus = b }

// NoteLive fences a note file write against the note's live room, then resets the room so the write wins (ADR 0109).
type NoteLive interface {
	Reset(ctx context.Context, messageID string, write func(context.Context) error) error
}

// SetNoteLive wires the live rooms a note file write must win over; without it a write touches only the file.
func (s *Service) SetNoteLive(l NoteLive) { s.noteLive = l }

// Membership answers who belongs to a workspace, so a DM or a private channel only ever holds its own members.
type Membership interface {
	IsMember(ctx context.Context, userID, workspaceID string) (bool, error)
	MemberIDs(ctx context.Context, workspaceID string) ([]string, error)
}

// ThreadGate checks a ticket or interview thread through its project, so threads follow Project access (ADR 0097).
type ThreadGate interface {
	RequireTicket(ctx context.Context, ticketID string, action permissions.Action) error
	// RequireTickets is RequireTicket for many tickets: the ids it lets through, each refused ticket left out.
	RequireTickets(ctx context.Context, ticketIDs []string, action permissions.Action) (map[string]bool, error)
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// TicketProjects is the projects whose tickets RequireTickets lets through for action, all for every project.
	TicketProjects(ctx context.Context, action permissions.Action) (projectIDs []string, all bool, err error)
}

// Standing: the Owner reads every channel, and a channel's rules may deny anyone else reading or posting in it.
type Standing interface {
	IsOwner(ctx context.Context, userID, workspaceID string) (bool, error)
	ChannelsDenied(ctx context.Context, userID, workspaceID string, channelIDs []string) (map[string]bool, error)
	// ChannelPost is nil when userID may post in the channel, else forbidden naming what refused it (ADR 0150).
	ChannelPost(ctx context.Context, userID, workspaceID, channelID string) error
}

// TicketRef is a ticket as a message's link shows it; Key is empty in a project with no prefix.
type TicketRef struct {
	Key   string
	Title string
}

// TicketRefs names the tickets among ticketIDs the caller reads; one it may not read, or that is gone, is left out.
type TicketRefs interface {
	TicketRefs(ctx context.Context, ticketIDs []string) (map[string]TicketRef, error)
}

// SetTicketRefs wires the lookup a message list names its filed tickets with; unset, a list names none.
func (s *Service) SetTicketRefs(r TicketRefs) { s.tickets = r }

// SetStanding wires the Owner and channel rule lookups; unset, nobody is the Owner and no rule denies.
func (s *Service) SetStanding(st Standing) { s.standing = st }

// SetMembership wires the membership lookup; unset, only the server's own calls may start a DM.
func (s *Service) SetMembership(m Membership) { s.members = m }

// Gate is the permission check a conversation passes before the caller reads or starts one (the access domain,
// ADR 0042); permissions.Member asks only that the caller belongs to the workspace.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
}

// SetGate wires the permission check; unset, only the server's own calls pass.
func (s *Service) SetGate(g Gate) { s.gate = g }

func (s *Service) require(ctx context.Context, workspaceID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.Require(ctx, workspaceID, action)
}

// projectThread reports a kind read through its project: a ticket, interview, or stack thread.
func projectThread(kind Kind) bool {
	return kind == KindTicketThread || kind == KindInterviewThread || kind == KindStackThread
}

// requireGate is the gate's part of reading c: a ticket or interview thread through its project, else membership.
func (s *Service) requireGate(ctx context.Context, c *Conversation) error {
	switch c.Kind {
	case KindTicketThread:
		return s.threads.RequireTicket(ctx, c.TicketID, permissions.TicketsRead)
	case KindInterviewThread:
		return s.threads.RequireProject(ctx, c.ProjectID, permissions.MemoriesRead)
	case KindStackThread:
		return s.threads.RequireProject(ctx, c.ProjectID, permissions.StacksRead)
	case KindDocThread:
		// The docs:thread check on the doc that follows holds a project-scoped token to its projects (ADR 0249).
		return s.require(asPerson(ctx), c.WorkspaceID, permissions.Member)
	case KindDM:
		// A DM is read by its participants from any workspace they share, not only the one it started in (ADR 0141),
		// but never through a token held to projects, which no DM is in (ADR 0249).
		if heldToProjects(ctx) {
			return fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, c.ID)
		}
		return nil
	}
	return s.require(ctx, c.WorkspaceID, permissions.Member)
}

// asPerson asks about the token's person alone: a project-scoped token holds no workspace, so a thread's membership
// check reads its person's, and the thread's own project or doc check holds the token to its projects (ADR 0249).
func asPerson(ctx context.Context) context.Context {
	a, ok := identity.ActorFromCtx(ctx)
	if !ok {
		return ctx
	}
	a.Projects = nil
	return identity.WithActor(ctx, a)
}

// heldToProjects reports a request on a project-scoped token (ADR 0249).
func heldToProjects(ctx context.Context) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return len(a.Projects) > 0
}

// requireRead checks callerID (the actor when empty) may read c: the gate's part, then the person's own.
func (s *Service) requireRead(ctx context.Context, c *Conversation, callerID string) error {
	if err := s.requireGate(ctx, c); err != nil {
		return err
	}
	if callerID == "" {
		actor, ok := identity.ActorFromCtx(ctx)
		if !ok {
			return nil
		}
		callerID = actor.ID
	}
	viewerReads, err := s.viewerReads(ctx, c)
	if err != nil {
		return err
	}
	if !viewerReads {
		return fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, c.ID)
	}
	if c.Kind == KindDocThread {
		if err := s.requireThread(ctx, callerID, c.DocID); err != nil {
			return err
		}
	}
	return s.reads(ctx, callerID, c)
}

// viewerReads is whether the person viewing as the actor could read c too, when c is members-only: a DM or private
// channel is shown in a view only to a viewer who is in it (ADR 0160). Any other request, and any other conversation, passes.
func (s *Service) viewerReads(ctx context.Context, c *Conversation) (bool, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.Viewer == nil || !c.MembersOnly() {
		return true, nil
	}
	err := s.reads(ctx, actor.Viewer.ID, c)
	if err != nil && !permissions.Refused(err) {
		return false, err
	}
	return err == nil, nil
}

// reads is the person's part of reading c beyond its threads: a DM's participants, a channel's standing.
func (s *Service) reads(ctx context.Context, userID string, c *Conversation) error {
	if c.Kind == KindDM && !slices.Contains(c.ParticipantIDs, userID) {
		return fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, c.ID)
	}
	if c.Kind == KindDM {
		return permissions.RequireGiven(ctx, userID, permissions.ChatRead)
	}
	if c.Kind != KindChannel && c.Kind != KindVoiceChannel {
		return nil
	}
	visible, err := s.readsChannel(ctx, userID, c)
	if err != nil {
		return err
	}
	if !visible {
		return fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, c.ID)
	}
	return nil
}

// requirePost is the posting check: reading c, and in a channel channels:post (ADR 0150); every other conversation
// takes only its read, and a direct message a scoped token's chat:write, since the person needs no permission for theirs.
func (s *Service) requirePost(ctx context.Context, c *Conversation, userID string) error {
	if err := s.requireRead(ctx, c, userID); err != nil {
		return err
	}
	if c.Kind == KindDM {
		return permissions.RequireGiven(ctx, userID, permissions.ChatWrite)
	}
	if (c.Kind != KindChannel && c.Kind != KindVoiceChannel) || s.standing == nil || userID == "" {
		return nil
	}
	return s.standing.ChannelPost(ctx, userID, c.WorkspaceID, c.ID)
}

// readsChannel: a channel is read by its members (every member if public) unless its rules deny them.
func (s *Service) readsChannel(ctx context.Context, userID string, c *Conversation) (bool, error) {
	denied, err := s.deniedChannels(ctx, userID, []*Conversation{c})
	if err != nil {
		return false, err
	}
	return s.readsChannelUnless(ctx, userID, c, denied[c.ID])
}

// readsChannelUnless is readsChannel with the channel's rules already read, so a list reads them once for every row.
func (s *Service) readsChannelUnless(ctx context.Context, userID string, c *Conversation, denied bool) (bool, error) {
	if !c.Private {
		return !denied, nil
	}
	if slices.Contains(c.ParticipantIDs, userID) && !denied {
		return true, nil
	}
	return s.standingOf(ctx, Standing.IsOwner, userID, c.WorkspaceID)
}

// deniedChannels is which channels of cs a rule denies userID, read in one statement per workspace.
func (s *Service) deniedChannels(ctx context.Context, userID string, cs []*Conversation) (map[string]bool, error) {
	out := map[string]bool{}
	if s.standing == nil || userID == "" {
		return out, nil
	}
	byWorkspace := map[string][]string{}
	for _, c := range cs {
		if c.Kind == KindChannel || c.Kind == KindVoiceChannel {
			byWorkspace[c.WorkspaceID] = append(byWorkspace[c.WorkspaceID], c.ID)
		}
	}
	for workspaceID, ids := range byWorkspace {
		denied, err := s.standing.ChannelsDenied(ctx, userID, workspaceID, ids)
		if err != nil {
			return nil, fmt.Errorf("channel rules of %s in workspace %s: %w", userID, workspaceID, err)
		}
		maps.Copy(out, denied)
	}
	return out, nil
}

func (s *Service) standingOf(ctx context.Context, ask func(Standing, context.Context, string, string) (bool, error), userID, workspaceID string) (bool, error) {
	if s.standing == nil || userID == "" {
		return false, nil
	}
	answer, err := ask(s.standing, ctx, userID, workspaceID)
	if err != nil {
		return false, fmt.Errorf("standing of %s in workspace %s: %w", userID, workspaceID, err)
	}
	return answer, nil
}

// NewService wires the chat use-cases over the given repo.
func NewService(repo Repo, threads ThreadGate) *Service {
	return &Service{repo: repo, threads: threads, now: time.Now}
}

// SetDocAccess wires the access domain's docs:thread check (ADR 0017); a nil checker fails closed.
func (s *Service) SetDocAccess(a DocAccess) {
	s.docAccess = a
}

// SetReviewFolders wires the docs domain's Require review check, which keeps an agent from resolving a person's comment.
func (s *Service) SetReviewFolders(r ReviewFolders) {
	s.review = r
}

// CreateChannel creates a workspace-scoped public channel; it takes channels:write in the workspace.
func (s *Service) CreateChannel(ctx context.Context, workspaceID, creatorUserID, name string) (*Conversation, error) {
	return s.createChannelKind(ctx, &Conversation{WorkspaceID: workspaceID, Kind: KindChannel, Name: name, CreatedBy: creatorUserID}, nil)
}

// CreateVoiceChannel creates a public voice channel; internal/voice owns the LiveKit side.
func (s *Service) CreateVoiceChannel(ctx context.Context, workspaceID, creatorUserID, name string) (*Conversation, error) {
	return s.createChannelKind(ctx, &Conversation{WorkspaceID: workspaceID, Kind: KindVoiceChannel, Name: name, CreatedBy: creatorUserID}, nil)
}

// CreatePrivateChannel creates a text or voice channel whose members are its creator and memberIDs (ADR 0098).
func (s *Service) CreatePrivateChannel(ctx context.Context, workspaceID, creatorUserID, name string, kind Kind, memberIDs []string) (*Conversation, error) {
	if kind != KindChannel && kind != KindVoiceChannel {
		return nil, fmt.Errorf("%w: only a channel or voice channel can be private, not a %s", apperrs.ErrInvalid, kind)
	}
	return s.createChannelKind(ctx, &Conversation{WorkspaceID: workspaceID, Kind: kind, Name: name, CreatedBy: creatorUserID, Private: true}, memberIDs)
}

// createChannelKind is the shared create path; a workspace's own #general needs no channels:write.
func (s *Service) createChannelKind(ctx context.Context, c *Conversation, memberIDs []string) (*Conversation, error) {
	c.WorkspaceID = strings.TrimSpace(c.WorkspaceID)
	if c.WorkspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	c.CreatedBy = strings.TrimSpace(c.CreatedBy)
	if c.CreatedBy == "" {
		return nil, fmt.Errorf("%w: creator id is required", apperrs.ErrInvalid)
	}
	name, err := channelName(c.Name)
	if err != nil {
		return nil, err
	}
	c.Name = name
	if c.General {
		return s.createConversation(ctx, c, []string{c.CreatedBy})
	}
	if err := s.require(ctx, c.WorkspaceID, permissions.ChannelsWrite); err != nil {
		return nil, err
	}
	if !c.Private {
		return s.createConversation(ctx, c, []string{c.CreatedBy})
	}
	members := cleanIDs(append([]string{c.CreatedBy}, memberIDs...))
	if err := s.requireMembers(ctx, c.WorkspaceID, members); err != nil {
		return nil, err
	}
	c.ParticipantIDs = members
	return s.createConversation(ctx, c, members)
}

// channelName is the one validation a channel's name goes through, on create and on rename.
func channelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: channel name is required", apperrs.ErrInvalid)
	}
	return name, limits.Name("a channel's name", name, "")
}

// EnsureGeneralChannel idempotently creates a workspace's #general channel (tenancy's ChannelGate seam).
func (s *Service) EnsureGeneralChannel(ctx context.Context, workspaceID, creatorUserID string) error {
	_, err := s.createChannelKind(ctx, &Conversation{WorkspaceID: workspaceID, Kind: KindChannel, Name: GeneralChannelName, CreatedBy: creatorUserID, General: true}, nil)
	if err != nil && !errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("ensure general channel for workspace %s: %w", workspaceID, err)
	}
	return nil
}

// RenameChannel renames a text or voice channel through the same name rules as creating one; it takes channels:write.
func (s *Service) RenameChannel(ctx context.Context, id, name string) (*Conversation, error) {
	name, err := channelName(name)
	if err != nil {
		return nil, err
	}
	c, err := s.manageableChannel(ctx, id, permissions.ChannelsWrite)
	if err != nil {
		return nil, err
	}
	if c.Name == name {
		return c, nil
	}
	renamed := *c
	renamed.Name, renamed.UpdatedAt = name, s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicConversationUpdated, Payload: ConversationUpdatedEvent{
		ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Kind: c.Kind, Name: name, PreviousName: c.Name, ActorID: actorID(ctx),
		MembersOnly: c.Private,
	}}
	if err := s.repo.RenameConversation(ctx, c.ID, name, renamed.UpdatedAt, evt); err != nil {
		return nil, fmt.Errorf("rename %s conversation: %w", c.Kind, err)
	}
	return &renamed, nil
}

// DeleteChannel deletes a text or voice channel with its messages under channels:delete; #general is never deleted.
func (s *Service) DeleteChannel(ctx context.Context, id string) (*Conversation, error) {
	c, err := s.manageableChannel(ctx, id, permissions.ChannelsDelete)
	if err != nil {
		return nil, err
	}
	if c.General {
		return nil, fmt.Errorf("%w: #%s is the workspace's general channel, which can be renamed but not deleted", apperrs.ErrInvalid, c.Name)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicConversationDeleted, Payload: ConversationDeletedEvent{
		ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Kind: c.Kind, Name: c.Name, ActorID: actorID(ctx),
		Private: c.Private, MemberIDs: c.ParticipantIDs, MembersOnly: c.Private,
	}}
	if err := s.repo.DeleteConversation(ctx, c.ID, evt); err != nil {
		return nil, fmt.Errorf("delete %s conversation: %w", c.Kind, err)
	}
	return c, nil
}

// ReadsDeleted reports whether the caller could read the channel a chat.conversation.deleted event removed.
func (s *Service) ReadsDeleted(ctx context.Context, e ConversationDeletedEvent) bool {
	c := &Conversation{ID: e.ConversationID, WorkspaceID: e.WorkspaceID, Kind: e.Kind, Private: e.Private, ParticipantIDs: e.MemberIDs}
	return s.requireRead(ctx, c, "") == nil
}

// SetChannelPrivate switches a channel private, keeping the caller and keepUserIDs, or public (ADR 0098).
func (s *Service) SetChannelPrivate(ctx context.Context, id string, private bool, keepUserIDs []string) (*Conversation, error) {
	c, err := s.manageableChannel(ctx, id, permissions.ChannelsWrite)
	if err != nil {
		return nil, err
	}
	if c.General {
		return nil, fmt.Errorf("%w: #%s is the workspace's general channel, which is always public", apperrs.ErrInvalid, c.Name)
	}
	if c.Private == private {
		return c, nil
	}
	actor := actorID(ctx)
	if !private {
		return s.switchPrivate(ctx, c, false, nil, nil)
	}
	members := cleanIDs(append([]string{actor}, keepUserIDs...))
	if len(members) == 0 {
		return nil, fmt.Errorf("%w: a private channel needs at least one member", apperrs.ErrInvalid)
	}
	if err := s.requireMembers(ctx, c.WorkspaceID, members); err != nil {
		return nil, err
	}
	everyone, err := s.workspaceMemberIDs(ctx, c.WorkspaceID)
	if err != nil {
		return nil, err
	}
	removed := slices.DeleteFunc(everyone, func(id string) bool { return slices.Contains(members, id) })
	return s.switchPrivate(ctx, c, true, members, removed)
}

func (s *Service) switchPrivate(ctx context.Context, c *Conversation, private bool, members, removed []string) (*Conversation, error) {
	switched := *c
	switched.Private, switched.ParticipantIDs, switched.UpdatedAt = private, members, s.now().UTC()
	evt := s.membersChanged(ctx, &switched, members, removed)
	if err := s.repo.SetChannelPrivate(ctx, c.ID, private, members, switched.UpdatedAt, evt); err != nil {
		return nil, fmt.Errorf("set %s conversation private: %w", c.Kind, err)
	}
	return &switched, nil
}

// AddChannelMembers adds workspace members to a private channel; anyone who reads it may (ADR 0098).
func (s *Service) AddChannelMembers(ctx context.Context, id string, userIDs []string) (*Conversation, error) {
	c, err := s.privateChannel(ctx, id)
	if err != nil {
		return nil, err
	}
	added := slices.DeleteFunc(cleanIDs(userIDs), func(id string) bool { return slices.Contains(c.ParticipantIDs, id) })
	if len(added) == 0 {
		return c, nil
	}
	if err := s.requireMembers(ctx, c.WorkspaceID, added); err != nil {
		return nil, err
	}
	updated := *c
	updated.ParticipantIDs = append(slices.Clone(c.ParticipantIDs), added...)
	evt := s.membersChanged(ctx, &updated, added, nil)
	if err := s.repo.AddParticipants(ctx, c.ID, added, s.now().UTC(), evt); err != nil {
		return nil, fmt.Errorf("add members to %s conversation: %w", c.Kind, err)
	}
	return &updated, nil
}

// LastMemberStays refuses emptying a private channel, which nobody in it could open again.
func LastMemberStays(channel string) error {
	return fmt.Errorf("%w: the last member cannot leave #%s; make it public or delete it instead", apperrs.ErrInvalid, channel)
}

// RemoveChannelMembers removes people from a private channel; removing anyone but yourself takes channels:write.
func (s *Service) RemoveChannelMembers(ctx context.Context, id string, userIDs []string) (*Conversation, error) {
	c, err := s.privateChannel(ctx, id)
	if err != nil {
		return nil, err
	}
	userIDs = cleanIDs(userIDs)
	if len(userIDs) == 0 {
		return nil, fmt.Errorf("%w: name at least one member to remove", apperrs.ErrInvalid)
	}
	actor := actorID(ctx)
	if slices.ContainsFunc(userIDs, func(id string) bool { return id != actor }) {
		if err := s.require(ctx, c.WorkspaceID, permissions.ChannelsWrite); err != nil {
			return nil, err
		}
	}
	removed := slices.DeleteFunc(slices.Clone(userIDs), func(id string) bool { return !slices.Contains(c.ParticipantIDs, id) })
	if len(removed) == 0 {
		return c, nil
	}
	remaining := slices.DeleteFunc(slices.Clone(c.ParticipantIDs), func(id string) bool { return slices.Contains(removed, id) })
	if len(remaining) == 0 {
		return nil, LastMemberStays(c.Name)
	}
	updated := *c
	updated.ParticipantIDs = remaining
	evt := s.membersChanged(ctx, &updated, nil, removed)
	if err := s.repo.RemoveParticipants(ctx, c.ID, removed, evt); err != nil {
		return nil, fmt.Errorf("remove members from %s conversation: %w", c.Kind, err)
	}
	return &updated, nil
}

// privateChannel checks, in order, that the caller reads the conversation and that it is a private channel.
func (s *Service) privateChannel(ctx context.Context, id string) (*Conversation, error) {
	c, err := s.readableChannel(ctx, id, "has members to manage")
	if err != nil {
		return nil, err
	}
	if !c.Private {
		return nil, fmt.Errorf("%w: #%s is public, so every member reads it; make it private to choose its members", apperrs.ErrInvalid, c.Name)
	}
	return c, nil
}

func (s *Service) membersChanged(ctx context.Context, c *Conversation, added, removed []string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicConversationMembersChanged, Payload: ConversationMembersChangedEvent{
		ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Private: c.Private,
		AddedUserIDs: added, RemovedUserIDs: removed, ActorID: actorID(ctx), MembersOnly: c.Private,
	}}
}

func (s *Service) workspaceMemberIDs(ctx context.Context, workspaceID string) ([]string, error) {
	if s.members == nil {
		return nil, nil
	}
	ids, err := s.members.MemberIDs(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", workspaceID, err)
	}
	return ids, nil
}

// cleanIDs trims blanks and drops duplicates, keeping order.
func cleanIDs(in []string) []string {
	out, seen := make([]string, 0, len(in)), make(map[string]bool, len(in))
	for _, id := range in {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// readableChannel checks, in order, that the caller reads the conversation and that it is a channel; only words the refusal.
func (s *Service) readableChannel(ctx context.Context, id, only string) (*Conversation, error) {
	c, err := s.loadConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireRead(ctx, c, ""); err != nil {
		return nil, err
	}
	if c.Kind != KindChannel && c.Kind != KindVoiceChannel {
		return nil, fmt.Errorf("%w: only a channel or voice channel %s, not a %s", apperrs.ErrInvalid, only, c.Kind)
	}
	return c, nil
}

// manageableChannel checks, in order, that the caller reads the conversation, that it is a channel, and holds action.
func (s *Service) manageableChannel(ctx context.Context, id string, action permissions.Action) (*Conversation, error) {
	c, err := s.readableChannel(ctx, id, "can be renamed or deleted")
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, c.WorkspaceID, action); err != nil {
		return nil, err
	}
	return c, nil
}

func actorID(ctx context.Context) string {
	actor, _ := identity.ActorFromCtx(ctx)
	return actor.ID
}
