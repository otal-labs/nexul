package chat

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// MessageForTicket returns a live message and its conversation when the caller may read them, for a ticket made from it.
func (s *Service) MessageForTicket(ctx context.Context, messageID string) (*Message, *Conversation, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return nil, nil, fmt.Errorf("%w: message id is required", apperrs.ErrInvalid)
	}
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", messageID, err)
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", messageID, err)
	}
	if err := s.requireRead(ctx, c, ""); err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", messageID, err)
	}
	if m.DeletedAt != nil {
		return nil, nil, fmt.Errorf("%w: message %s was deleted", apperrs.ErrNotFound, messageID)
	}
	return m, c, nil
}

// ByBot reports a message a bot posted, the only kind a crash report comes from.
func (m *Message) ByBot() bool { return m.AuthorKind == AuthorBot }

// OpenBotMessage returns a live message a bot posted where every member of its workspace reads, and its conversation;
// the server's own read, so unchecked, for an automation that has no person to check.
func (s *Service) OpenBotMessage(ctx context.Context, messageID string) (*Message, *Conversation, error) {
	m, err := s.repo.GetMessage(ctx, strings.TrimSpace(messageID))
	if err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", messageID, err)
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, nil, fmt.Errorf("message %s: %w", messageID, err)
	}
	if !m.ByBot() || m.DeletedAt != nil || c.MembersOnly() {
		return nil, nil, fmt.Errorf("%w: message %s", apperrs.ErrNotFound, messageID)
	}
	return m, c, nil
}

// LinkTicket marks the ticket made from a message and pushes the message to its readers; the server's own seam, so
// unchecked: the caller already read the message through MessageForTicket.
func (s *Service) LinkTicket(ctx context.Context, messageID, ticketID string) error {
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return fmt.Errorf("link ticket to message %s: %w", messageID, err)
	}
	membersOnly, err := s.MembersOnly(ctx, m.ConversationID)
	if err != nil {
		return fmt.Errorf("link ticket to message %s: %w", messageID, err)
	}
	now := s.now().UTC()
	m.TicketID, m.UpdatedAt = ticketID, now
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageUpdated, Payload: MessageUpdatedEvent{Message: *m, MembersOnly: membersOnly}}
	if err := s.repo.SetMessageTicket(ctx, messageID, ticketID, now, evt); err != nil {
		return fmt.Errorf("link ticket to message %s: %w", messageID, err)
	}
	return nil
}
