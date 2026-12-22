package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// noMessage answers a message the caller may not use exactly as one that does not exist, so it never says one is hidden.
func noMessage(id string) error {
	return fmt.Errorf("%w: no message %s you can read", apperrs.ErrNotFound, id)
}

// messageIn reads a live message and its conversation when may lets the caller, else noMessage.
func (s *Service) messageIn(ctx context.Context, id string, may func(*Message, *Conversation) error) (*Message, *Conversation, error) {
	if id = strings.TrimSpace(id); id == "" {
		return nil, nil, fmt.Errorf("%w: message id is required", apperrs.ErrInvalid)
	}
	m, err := s.repo.GetMessage(ctx, id)
	if err == nil && m.DeletedAt != nil {
		return nil, nil, noMessage(id)
	}
	var c *Conversation
	if err == nil {
		c, err = s.repo.GetConversation(ctx, m.ConversationID)
	}
	if err == nil {
		err = may(m, c)
	}
	if errors.Is(err, apperrs.ErrNotFound) || permissions.Refused(err) {
		return nil, nil, noMessage(id)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", id, err)
	}
	return m, c, nil
}

// MessageForTicket returns a live message and its conversation when the caller may read them, for a ticket made from it.
func (s *Service) MessageForTicket(ctx context.Context, messageID string) (*Message, *Conversation, error) {
	return s.messageIn(ctx, messageID, func(_ *Message, c *Conversation) error { return s.requireRead(ctx, c, "") })
}

// ByBot reports a message a bot posted, the only kind a crash report comes from.
func (m *Message) ByBot() bool { return m.AuthorKind == AuthorBot }

// BotMessageForReport returns a live message a bot posted in workspaceID and its conversation, for a ticket about the
// report in it: one the calling person may read, or, for an automation that has no person, one its whole workspace reads.
func (s *Service) BotMessageForReport(ctx context.Context, workspaceID, messageID string) (*Message, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	m, _, err := s.messageIn(ctx, messageID, func(m *Message, c *Conversation) error {
		if !m.ByBot() || c.WorkspaceID != workspaceID || (actor.ID == "" && c.MembersOnly()) {
			return apperrs.ErrNotFound
		}
		if actor.ID == "" {
			return nil
		}
		return s.requireRead(ctx, c, "")
	})
	return m, err
}

// TicketLinked is the event that shows a message's readers the ticket made from it, for the write that links the two;
// the server's own seam, so unchecked: the caller already read the message.
func (s *Service) TicketLinked(ctx context.Context, messageID, ticketID string) (eventbus.OutboxEvent, error) {
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return eventbus.OutboxEvent{}, fmt.Errorf("link ticket to message %s: %w", messageID, err)
	}
	membersOnly, err := s.MembersOnly(ctx, m.ConversationID)
	if err != nil {
		return eventbus.OutboxEvent{}, fmt.Errorf("link ticket to message %s: %w", messageID, err)
	}
	m.TicketID, m.UpdatedAt = ticketID, s.now().UTC()
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageUpdated, Payload: MessageUpdatedEvent{Message: *m, MembersOnly: membersOnly}}, nil
}
