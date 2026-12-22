package tickets

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// SetPriority sets a ticket's priority in place; an empty one clears it and the same one writes nothing. It publishes
// ticket.updated, which every client already follows, so no reader needs a new topic.
func (s *Service) SetPriority(ctx context.Context, id, priority string) (*Ticket, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	p, err := ParsePriority(priority)
	if err != nil {
		return nil, err
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set priority on ticket %s: %w", id, err)
	}
	if current.Priority == p {
		return current, nil
	}
	updated := *current
	updated.Priority = p
	updated.UpdatedAt = s.now().UTC()
	updated.Revision++
	actor := ActorOf(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Ticket: updated, ActorID: actor.UserID}}
	if err := s.repo.UpdatePriority(ctx, id, p, s.changed(actor, FieldPriority, string(current.Priority), string(p)), evt); err != nil {
		return nil, fmt.Errorf("set priority on ticket %s: %w", id, err)
	}
	return &updated, nil
}

// RaisePriority lifts a ticket to p for actor, never lowering one already at or above it. It records the history change
// and publishes nothing, for a move that publishes the ticket itself right after, such as a regression's reopen.
func (s *Service) RaisePriority(ctx context.Context, id string, p Priority, actor Actor) error {
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("raise priority on ticket %s: %w", id, err)
	}
	if current.Priority.Rank() >= p.Rank() {
		return nil
	}
	if err := s.repo.UpdatePriority(ctx, id, p, s.changed(actor, FieldPriority, string(current.Priority), string(p))); err != nil {
		return fmt.Errorf("raise priority on ticket %s: %w", id, err)
	}
	return nil
}

// cleanPriorities reads each priority a filter names, refusing one that is none of them.
func cleanPriorities(in []Priority) ([]Priority, error) {
	out := make([]Priority, 0, len(in))
	for _, p := range in {
		parsed, err := ParsePriority(string(p))
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}
