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
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// CreateDM creates a direct-message conversation; each call is a new one. It takes chat:write, except a DM whose other
// participants are all Owners of the workspace, which takes membership alone, so someone with no role can reach one.
func (s *Service) CreateDM(ctx context.Context, workspaceID, creatorUserID string, participantUserIDs []string) (*Conversation, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	creatorUserID = strings.TrimSpace(creatorUserID)
	if creatorUserID == "" {
		return nil, fmt.Errorf("%w: creator id is required", apperrs.ErrInvalid)
	}
	participants := dedupeParticipants(creatorUserID, participantUserIDs)
	action, err := s.dmAction(ctx, workspaceID, participants[1:])
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, workspaceID, action); err != nil {
		return nil, err
	}
	if err := s.requireMembers(ctx, workspaceID, participants); err != nil {
		return nil, err
	}
	return s.createConversation(ctx, &Conversation{
		WorkspaceID: workspaceID,
		Kind:        KindDM,
		CreatedBy:   creatorUserID,
	}, participants)
}

// dmAction is what starting a DM with others takes: membership when every one of them is an Owner, else chat:write.
func (s *Service) dmAction(ctx context.Context, workspaceID string, others []string) (permissions.Action, error) {
	if len(others) == 0 {
		return permissions.ChatWrite, nil
	}
	for _, id := range others {
		owner, err := s.standingOf(ctx, Standing.IsOwner, id, workspaceID)
		if err != nil || !owner {
			return permissions.ChatWrite, err
		}
	}
	return permissions.Member, nil
}

// requireMembers refuses a participant outside the workspace as not found, the same answer for someone who does not
// exist, so a DM never confirms who is registered elsewhere.
func (s *Service) requireMembers(ctx context.Context, workspaceID string, userIDs []string) error {
	if s.members == nil {
		return permissions.Ungated(ctx)
	}
	for _, id := range userIDs {
		ok, err := s.members.IsMember(ctx, id, workspaceID)
		if err != nil {
			return fmt.Errorf("check member %s: %w", id, err)
		}
		if !ok {
			return fmt.Errorf("%w: no member %s in this workspace", apperrs.ErrNotFound, id)
		}
	}
	return nil
}

// GetOrCreateTicketThread lazily creates the thread; a losing race just re-fetches.
func (s *Service) GetOrCreateTicketThread(ctx context.Context, workspaceID, ticketID, creatorUserID string) (*Conversation, error) {
	ticketID = strings.TrimSpace(ticketID)
	if ticketID == "" {
		return nil, fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	existing, err := s.repo.GetTicketThread(ctx, ticketID)
	if err == nil {
		return existing, s.requireRead(ctx, existing, creatorUserID)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get ticket thread for ticket %s: %w", ticketID, err)
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	thread := &Conversation{WorkspaceID: workspaceID, Kind: KindTicketThread, TicketID: ticketID}
	if err := s.requireNewThread(ctx, thread); err != nil {
		return nil, err
	}
	creatorUserID = strings.TrimSpace(creatorUserID)
	if creatorUserID == "" {
		return nil, fmt.Errorf("%w: creator id is required", apperrs.ErrInvalid)
	}
	thread.CreatedBy = creatorUserID
	created, err := s.createConversation(ctx, thread, []string{creatorUserID})
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	existing, getErr := s.repo.GetTicketThread(ctx, ticketID)
	if getErr != nil {
		return nil, fmt.Errorf("get ticket thread for ticket %s after conflict: %w", ticketID, getErr)
	}
	return existing, nil
}

// GetOrCreateDocThread lazily creates the thread; a losing race just re-fetches. callerID must already
// hold docs:thread on docID, checked here so the gateway and MCP message tools agree (ADR 0057).
func (s *Service) GetOrCreateDocThread(ctx context.Context, workspaceID, docID, callerID string) (*Conversation, error) {
	docID = strings.TrimSpace(docID)
	if docID == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	callerID = strings.TrimSpace(callerID)
	if callerID == "" {
		return nil, fmt.Errorf("%w: caller id is required", apperrs.ErrInvalid)
	}
	if !s.canThread(ctx, callerID, docID) {
		return nil, s.threadRefusal(ctx, callerID, docID)
	}
	existing, err := s.repo.GetDocThread(ctx, docID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get doc thread for doc %s: %w", docID, err)
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	created, err := s.createConversation(ctx, &Conversation{
		WorkspaceID: workspaceID,
		Kind:        KindDocThread,
		DocID:       docID,
		CreatedBy:   callerID,
	}, []string{callerID})
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	existing, getErr := s.repo.GetDocThread(ctx, docID)
	if getErr != nil {
		return nil, fmt.Errorf("get doc thread for doc %s after conflict: %w", docID, getErr)
	}
	return existing, nil
}

// GetOrCreateInterviewThread lazily creates a project's interview thread; a losing race just re-fetches.
func (s *Service) GetOrCreateInterviewThread(ctx context.Context, workspaceID, projectID, creatorUserID string) (*Conversation, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	existing, err := s.repo.GetInterviewThread(ctx, projectID)
	if err == nil {
		return existing, s.requireRead(ctx, existing, creatorUserID)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get interview thread for project %s: %w", projectID, err)
	}
	workspaceID, creatorUserID = strings.TrimSpace(workspaceID), strings.TrimSpace(creatorUserID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	thread := &Conversation{WorkspaceID: workspaceID, Kind: KindInterviewThread, ProjectID: projectID}
	if err := s.requireNewThread(ctx, thread); err != nil {
		return nil, err
	}
	if creatorUserID == "" {
		return nil, fmt.Errorf("%w: creator id is required", apperrs.ErrInvalid)
	}
	thread.CreatedBy = creatorUserID
	created, err := s.createConversation(ctx, thread, []string{creatorUserID})
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	existing, getErr := s.repo.GetInterviewThread(ctx, projectID)
	if getErr != nil {
		return nil, fmt.Errorf("get interview thread for project %s after conflict: %w", projectID, getErr)
	}
	return existing, nil
}

// GetOrCreateStackThread lazily creates a stack's thread in its project; a losing race just re-fetches.
func (s *Service) GetOrCreateStackThread(ctx context.Context, workspaceID, projectID, stackID, creatorUserID string) (*Conversation, error) {
	stackID = strings.TrimSpace(stackID)
	if stackID == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	existing, err := s.repo.GetStackThread(ctx, stackID)
	if err == nil {
		return existing, s.requireRead(ctx, existing, creatorUserID)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get stack thread for stack %s: %w", stackID, err)
	}
	workspaceID, projectID, creatorUserID = strings.TrimSpace(workspaceID), strings.TrimSpace(projectID), strings.TrimSpace(creatorUserID)
	if workspaceID == "" || projectID == "" {
		return nil, fmt.Errorf("%w: workspace id and project id are required", apperrs.ErrInvalid)
	}
	thread := &Conversation{WorkspaceID: workspaceID, Kind: KindStackThread, ProjectID: projectID, StackID: stackID}
	if err := s.requireNewThread(ctx, thread); err != nil {
		return nil, err
	}
	if creatorUserID == "" {
		return nil, fmt.Errorf("%w: creator id is required", apperrs.ErrInvalid)
	}
	thread.CreatedBy = creatorUserID
	created, err := s.createConversation(ctx, thread, []string{creatorUserID})
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	existing, getErr := s.repo.GetStackThread(ctx, stackID)
	if getErr != nil {
		return nil, fmt.Errorf("get stack thread for stack %s after conflict: %w", stackID, getErr)
	}
	return existing, nil
}

// requireNewThread checks a thread about to start: membership of its workspace, then its project.
func (s *Service) requireNewThread(ctx context.Context, thread *Conversation) error {
	member := ctx
	if projectThread(thread.Kind) {
		member = asPerson(ctx)
	}
	if err := s.require(member, thread.WorkspaceID, permissions.Member); err != nil {
		return err
	}
	return s.requireGate(ctx, thread)
}

// ExistingThread returns a doc, ticket, interview, or stack thread without creating it, ErrNotFound until one exists; doc threads need docs:thread.
func (s *Service) ExistingThread(ctx context.Context, kind Kind, targetID, callerID string) (*Conversation, error) {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return nil, fmt.Errorf("%w: target id is required", apperrs.ErrInvalid)
	}
	var c *Conversation
	var err error
	switch kind {
	case KindDocThread:
		if !s.canThread(ctx, callerID, targetID) {
			return nil, s.threadRefusal(ctx, callerID, targetID)
		}
		c, err = s.repo.GetDocThread(ctx, targetID)
	case KindTicketThread:
		c, err = s.repo.GetTicketThread(ctx, targetID)
	case KindInterviewThread:
		c, err = s.repo.GetInterviewThread(ctx, targetID)
	case KindStackThread:
		c, err = s.repo.GetStackThread(ctx, targetID)
	default:
		return nil, fmt.Errorf("%w: %s conversations are not threads of a doc, ticket, or project", apperrs.ErrInvalid, kind)
	}
	if err != nil {
		return nil, fmt.Errorf("get %s for %s: %w", kind, targetID, err)
	}
	if err := s.requireRead(ctx, c, callerID); err != nil {
		return nil, err
	}
	return c, nil
}

// listed keeps the conversations the caller reads, asking about threads and channels' rules in one batch each.
func (s *Service) listed(ctx context.Context, userID string, cs []*Conversation) ([]*Conversation, error) {
	threads, err := s.readableThreads(ctx, userID, cs)
	if err != nil {
		return nil, err
	}
	denied, err := s.deniedChannels(ctx, userID, cs)
	if err != nil {
		return nil, err
	}
	out := make([]*Conversation, 0, len(cs))
	for _, c := range cs {
		viewerReads, err := s.viewerReads(ctx, c)
		if err != nil {
			return nil, err
		}
		if !viewerReads {
			continue
		}
		if readable, thread := threads[c.ID]; thread {
			if readable {
				out = append(out, c)
			}
			continue
		}
		if c.Kind == KindChannel || c.Kind == KindVoiceChannel {
			visible, err := s.readsChannelUnless(ctx, userID, c, denied[c.ID])
			if err != nil {
				return nil, err
			}
			if visible {
				out = append(out, c)
			}
			continue
		}
		err = s.reads(ctx, userID, c)
		if err != nil && !permissions.Refused(err) {
			return nil, err
		}
		if err == nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// readableThreads answers every doc, ticket, and interview thread in cs, by conversation id: docs:thread on the doc
// for all doc threads at once, tickets:read through each ticket's project for all ticket threads at once.
func (s *Service) readableThreads(ctx context.Context, userID string, cs []*Conversation) (map[string]bool, error) {
	docs := s.threadDocs(ctx, userID, cs)
	projects, err := s.threadProjects(ctx, cs)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range cs {
		switch {
		case c.Kind == KindDocThread:
			out[c.ID] = docs[c.DocID]
		case c.Kind == KindTicketThread:
			out[c.ID] = projects[c.TicketProjectID]
		case projectThread(c.Kind):
			err := s.requireGate(ctx, c)
			if err != nil && !permissions.Refused(err) {
				return nil, err
			}
			out[c.ID] = err == nil
		}
	}
	return out, nil
}

// threadDocs is which of cs's thread docs userID holds docs:thread on.
func (s *Service) threadDocs(ctx context.Context, userID string, cs []*Conversation) map[string]bool {
	var docIDs []string
	for _, c := range cs {
		if c.Kind == KindDocThread {
			docIDs = append(docIDs, c.DocID)
		}
	}
	if s.docAccess == nil || userID == "" || len(docIDs) == 0 {
		return nil
	}
	return s.docAccess.CanDocs(ctx, userID, "", docIDs, permissions.DocsThread)
}

// threadProjects is which projects of cs's ticket threads the caller reads tickets in, each asked about once.
func (s *Service) threadProjects(ctx context.Context, cs []*Conversation) (map[string]bool, error) {
	reads := map[string]bool{}
	for _, c := range cs {
		if _, asked := reads[c.TicketProjectID]; asked || c.Kind != KindTicketThread {
			continue
		}
		err := s.threads.RequireProject(ctx, c.TicketProjectID, permissions.TicketsRead)
		if err != nil && !permissions.Refused(err) {
			return nil, fmt.Errorf("ticket threads of project %s: %w", c.TicketProjectID, err)
		}
		reads[c.TicketProjectID] = err == nil
	}
	return reads, nil
}

// canThread reports whether userID holds docs:thread on docID; a service with no wired DocAccess fails closed.
func (s *Service) canThread(ctx context.Context, userID, docID string) bool {
	if s.docAccess == nil || userID == "" || docID == "" {
		return false
	}
	ok, err := s.docAccess.Can(ctx, userID, docID, permissions.DocsThread)
	return err == nil && ok
}

// threadRefusal is what userID is told without docs:thread on docID: not found for a doc they cannot read, as for one
// that does not exist, so the answer never tells them it is there (ADR 0148).
func (s *Service) threadRefusal(ctx context.Context, userID, docID string) error {
	if s.docAccess != nil && userID != "" {
		if reads, err := s.docAccess.Can(ctx, userID, docID, permissions.DocsRead); err != nil || !reads {
			return fmt.Errorf("%w: doc %s", apperrs.ErrNotFound, docID)
		}
	}
	return fmt.Errorf("%w: docs:thread required on doc %s", apperrs.ErrForbidden, docID)
}

// existingConversation is requireConversation for a read or a change that names a conversation by id: one that does
// not exist is not found, exactly as one the caller cannot read is.
func (s *Service) existingConversation(ctx context.Context, conversationID, callerID string) (*Conversation, error) {
	c, err := s.requireConversation(ctx, conversationID, callerID)
	if err == nil && c == nil {
		return nil, fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, conversationID)
	}
	return c, err
}

// requireConversation gates a conversation's messages behind reading it and returns it; one that doesn't exist yet is
// left to the caller's own error path, with a nil conversation.
func (s *Service) requireConversation(ctx context.Context, conversationID, callerID string) (*Conversation, error) {
	conv, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil {
		return nil, nil
	}
	return conv, s.requireRead(ctx, conv, callerID)
}

// createConversation is the shared create-and-enqueue path for CreateChannel/CreateDM/GetOrCreateTicketThread.
func (s *Service) createConversation(ctx context.Context, c *Conversation, participantIDs []string) (*Conversation, error) {
	now := s.now().UTC()
	c.ID = ids.New()
	c.CreatedAt = now
	c.UpdatedAt = now
	created := func(c Conversation) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicConversationCreated, Payload: ConversationCreatedEvent{Conversation: c, MembersOnly: c.MembersOnly()}}
	}
	if err := s.repo.CreateConversation(ctx, c, participantIDs, created); err != nil {
		return nil, fmt.Errorf("create %s conversation: %w", c.Kind, err)
	}
	return c, nil
}

// dedupeParticipants folds creatorUserID into participantUserIDs, trims blanks, and drops duplicates.
func dedupeParticipants(creatorUserID string, participantUserIDs []string) []string {
	seen := map[string]bool{creatorUserID: true}
	out := []string{creatorUserID}
	for _, id := range participantUserIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// HasTicketThreads batches the ticket-thread-exists check for the board's per-card indicator, leaving out threads
// the caller may not read.
func (s *Service) HasTicketThreads(ctx context.Context, ticketIDs []string) (map[string]bool, error) {
	cleaned := make([]string, 0, len(ticketIDs))
	for _, id := range ticketIDs {
		if id = strings.TrimSpace(id); id != "" {
			cleaned = append(cleaned, id)
		}
	}
	out, err := s.repo.HasTicketThreads(ctx, cleaned)
	if err != nil {
		return nil, fmt.Errorf("has ticket threads: %w", err)
	}
	visible, err := s.threads.RequireTickets(ctx, slices.Collect(maps.Keys(out)), permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("has ticket threads: %w", err)
	}
	return visible, nil
}

// TicketThreadsIn marks every ticket of a project that has a thread, for a caller already let in to list its tickets.
func (s *Service) TicketThreadsIn(ctx context.Context, projectID string) (map[string]bool, error) {
	out, err := s.repo.TicketThreadsIn(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("ticket threads of project %s: %w", projectID, err)
	}
	return out, nil
}

// GetConversation returns one conversation by id.
func (s *Service) GetConversation(ctx context.Context, id string) (*Conversation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	c, err := s.repo.GetConversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get conversation %s: %w", id, err)
	}
	if err := s.requireRead(ctx, c, ""); err != nil {
		return nil, fmt.Errorf("get conversation %s: %w", id, err)
	}
	return c, nil
}

// ReadCheck loads a conversation once and returns the check that each person's read takes, which answers what
// GetConversation answers them, so one load can serve everyone a frame about the conversation reaches.
func (s *Service) ReadCheck(ctx context.Context, id string) (func(context.Context) error, error) {
	return s.readCheck(ctx, id, false)
}

// CommentReadCheck is ReadCheck for a frame carrying a doc comment's anchor, the doc's own text, so docs:read too.
func (s *Service) CommentReadCheck(ctx context.Context, id string) (func(context.Context) error, error) {
	return s.readCheck(ctx, id, true)
}

func (s *Service) readCheck(ctx context.Context, id string, anchored bool) (func(context.Context) error, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	c, err := s.repo.GetConversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get conversation %s: %w", id, err)
	}
	return func(ctx context.Context) error {
		if err := s.requireRead(ctx, c, ""); err != nil {
			return fmt.Errorf("get conversation %s: %w", id, err)
		}
		if actor, _ := identity.ActorFromCtx(ctx); anchored && c.Kind == KindDocThread {
			return s.requireDocRead(ctx, actor.ID, c.DocID)
		}
		return nil
	}, nil
}

// SetAgentThread persists a conversation's durable T3 thread id.
func (s *Service) SetAgentThread(ctx context.Context, conversationID, threadID string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	if err := s.repo.SetAgentThread(ctx, conversationID, threadID); err != nil {
		return fmt.Errorf("set agent thread for conversation %s: %w", conversationID, err)
	}
	return nil
}

// MarkAgentSynced notes the messages held as sent as turn context, the newest of them made at at.
func (s *Service) MarkAgentSynced(ctx context.Context, conversationID string, at time.Time, held []string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	if err := s.repo.SetAgentSynced(ctx, conversationID, at.UTC(), held); err != nil {
		return fmt.Errorf("mark agent synced for conversation %s: %w", conversationID, err)
	}
	return nil
}

// MarkAgentSeen records the newest harness turn Nexul saw end on the conversation's agent thread.
func (s *Service) MarkAgentSeen(ctx context.Context, conversationID, marker string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	if err := s.repo.SetAgentSeen(ctx, conversationID, marker); err != nil {
		return fmt.Errorf("mark agent seen for conversation %s: %w", conversationID, err)
	}
	return nil
}

// ConversationsWithOpenAgentTurns are the ids of the conversations whose agent marker records turns under way, read by the
// server at boot.
func (s *Service) ConversationsWithOpenAgentTurns(ctx context.Context) ([]string, error) {
	return s.repo.ConversationsWithOpenAgentTurns(ctx)
}

// ConversationByAgentThread is the conversation whose agent thread is threadID, read by the server, never a person.
func (s *Service) ConversationByAgentThread(ctx context.Context, threadID string) (*Conversation, error) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return nil, fmt.Errorf("%w: agent thread id is required", apperrs.ErrInvalid)
	}
	c, err := s.repo.GetConversationByAgentThread(ctx, threadID)
	if err != nil {
		return nil, fmt.Errorf("get conversation for agent thread %s: %w", threadID, err)
	}
	return c, nil
}

func checkKinds(kinds []Kind) error {
	for _, k := range kinds {
		if !k.valid() {
			return fmt.Errorf("%w: %q is no conversation kind", apperrs.ErrInvalid, k)
		}
	}
	return nil
}

// ListConversations returns a user's chat surface: every public channel plus their other conversations, of kinds alone
// when any are named.
func (s *Service) ListConversations(ctx context.Context, workspaceID, userID string, kinds ...Kind) ([]*Conversation, error) {
	if err := checkKinds(kinds); err != nil {
		return nil, err
	}
	workspaceID, userID, err := s.lists(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	cs, err := s.repo.ListConversationsForUser(ctx, workspaceID, userID, kinds...)
	if err != nil {
		return nil, fmt.Errorf("list conversations for user %s: %w", userID, err)
	}
	return s.listed(ctx, userID, cs)
}

// lists refuses a list of a workspace's conversations to anyone but its members, and returns the ids trimmed.
func (s *Service) lists(ctx context.Context, workspaceID, userID string) (workspace, user string, err error) {
	workspaceID, userID = strings.TrimSpace(workspaceID), strings.TrimSpace(userID)
	if workspaceID == "" {
		return "", "", fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if userID == "" {
		return "", "", fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	return workspaceID, userID, s.require(ctx, workspaceID, permissions.Member)
}

// ListChannels is the text channels of ListConversations, read without the person's threads, which number as many as
// the tickets they joined.
func (s *Service) ListChannels(ctx context.Context, workspaceID, userID string) ([]*Conversation, error) {
	workspaceID, userID, err := s.lists(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	cs, err := s.repo.ListChannels(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list channels for user %s: %w", userID, err)
	}
	return s.listed(ctx, userID, cs)
}

// PageConversations is one window of ListConversations. Doc and ticket threads, which grow with the workspace's docs
// and the tickets a person joins, are decided by access in SQL; the rest, sized by the team, are checked row by row
// before paging so the total counts what the pages hold (ADR 0140). kinds, when any are named, narrow both.
func (s *Service) PageConversations(ctx context.Context, workspaceID, userID string, w paging.Window, kinds ...Kind) ([]*Conversation, int, error) {
	workspaceID, userID = strings.TrimSpace(workspaceID), strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return nil, 0, fmt.Errorf("%w: workspace id and user id are required", apperrs.ErrInvalid)
	}
	if err := checkKinds(kinds); err != nil {
		return nil, 0, err
	}
	if err := s.require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, 0, err
	}
	members, err := s.repo.ListMemberConversationsForUser(ctx, workspaceID, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("list conversations for user %s: %w", userID, err)
	}
	checked, err := s.listed(ctx, userID, members)
	if err != nil {
		return nil, 0, err
	}
	p := ConversationPage{WorkspaceID: workspaceID, UserID: userID, Kinds: kinds, Checked: make([]string, 0, len(checked))}
	for _, c := range checked {
		p.Checked = append(p.Checked, c.ID)
	}
	if s.docAccess != nil {
		reach, err := s.docAccess.DocsWith(ctx, userID, "", permissions.DocsThread)
		if err != nil {
			return nil, 0, fmt.Errorf("doc threads of %s: %w", userID, err)
		}
		p.Docs = &reach
	}
	if p.TicketProjects, p.AllTickets, err = s.threads.TicketProjects(ctx, permissions.TicketsRead); err != nil {
		return nil, 0, fmt.Errorf("ticket threads of %s: %w", userID, err)
	}
	cs, total, err := s.repo.PageConversations(ctx, p, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("page conversations for user %s: %w", userID, err)
	}
	return cs, total, nil
}
