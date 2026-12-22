package tickets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// MaxRunChildren is the most sub-tickets a run held to a narrowed toolset may leave under one ticket, so one planning run
// cannot fan a goal out into a board's worth of work (ADR 0274).
const MaxRunChildren = 20

// MaxRunTickets is the most tickets a run held to a narrowed toolset may file in all, sub-tickets included, so a run
// talked round by a ticket's text cannot flood a board (ADR 0341).
const MaxRunTickets = 50

// ErrRunTickets is a ticket past MaxRunTickets.
var ErrRunTickets = fmt.Errorf("%w: this run has filed %d tickets, the most a play run held to a narrowed toolset may file; stop here and say what is left for a person to file",
	apperrs.ErrConflict, MaxRunTickets)

// cappedRun is the trail of the narrowed play run behind ctx, whose tickets are counted; empty for anyone else.
func cappedRun(ctx context.Context) string {
	actor, _ := identity.ActorFromCtx(ctx)
	if !mcptool.Toolset(actor.Toolset).Narrowed() {
		return ""
	}
	return actor.Trail
}

// SetParent makes a ticket a sub-ticket of parentID, replacing any parent it had. Both sit in one project and the tree is
// one level deep, so a parent is never a sub-ticket and a sub-ticket never a parent, which also rules out a cycle.
func (s *Service) SetParent(ctx context.Context, id, parentID string) (*LinkSet, error) {
	id, parentID = strings.TrimSpace(id), strings.TrimSpace(parentID)
	if id == "" || parentID == "" {
		return nil, fmt.Errorf("%w: id and parent_id are required", apperrs.ErrInvalid)
	}
	if id == parentID {
		return nil, fmt.Errorf("%w: a ticket cannot be its own parent", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set parent of ticket %s: %w", id, err)
	}
	parent, err := s.load(ctx, parentID, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set parent of ticket %s: %w", id, err)
	}
	if err := s.canParent(ctx, t.ProjectID, parent); err != nil {
		return nil, fmt.Errorf("set parent of ticket %s: %w", id, err)
	}
	from, to, err := s.repo.ListLinkEnds(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("set parent of ticket %s: %w", id, err)
	}
	current := parentOf(from)
	if current == parentID {
		return s.Links(ctx, id)
	}
	if hasChildren(to) {
		return nil, fmt.Errorf("%w: %q has sub-tickets of its own, and sub-tickets go one level deep; detach them first", apperrs.ErrConflict, t.Title)
	}
	link := TicketLink{TicketID: id, Kind: LinkParent, TargetID: parentID, CreatedAt: s.now().UTC(), MaxChildren: RunChildCap(ctx)}
	var evts []eventbus.OutboxEvent
	if current != "" {
		evts = append(evts, linkEvent(TopicLinkDeleted, TicketLink{TicketID: id, Kind: LinkParent, TargetID: current, CreatedAt: link.CreatedAt}))
	}
	evts = append(evts, linkEvent(TopicLinkCreated, link))
	if err := s.repo.PutLink(ctx, link, s.changed(ActorOf(ctx), FieldParent, current, parentID), evts...); err != nil {
		return nil, fmt.Errorf("set parent of ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

// RemoveParent detaches a sub-ticket from its parent, leaving both tickets as they are; detaching none is a no-op.
func (s *Service) RemoveParent(ctx context.Context, id string) (*LinkSet, error) {
	id = strings.TrimSpace(id)
	if _, err := s.load(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("remove parent of ticket %s: %w", id, err)
	}
	from, _, err := s.repo.ListLinkEnds(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("remove parent of ticket %s: %w", id, err)
	}
	current := parentOf(from)
	if current == "" {
		return s.Links(ctx, id)
	}
	if err := s.detach(ctx, id, current, s.changed(ActorOf(ctx), FieldParent, current, "")); err != nil {
		return nil, fmt.Errorf("remove parent of ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

func (s *Service) detach(ctx context.Context, childID, parentID string, changes []Change) error {
	link := TicketLink{TicketID: childID, Kind: LinkParent, TargetID: parentID, CreatedAt: s.now().UTC()}
	_, err := s.repo.DeleteLink(ctx, link, nil, changes, linkEvent(TopicLinkDeleted, link))
	return err
}

// canParent refuses a parent in another project, or one that is itself a sub-ticket.
func (s *Service) canParent(ctx context.Context, projectID string, parent *Ticket) error {
	if parent.ProjectID != projectID {
		return fmt.Errorf("%w: %q is in another project, and a sub-ticket lives in its parent's project", apperrs.ErrInvalid, parent.Title)
	}
	from, _, err := s.repo.ListLinkEnds(ctx, parent.ID)
	if err != nil {
		return err
	}
	if parentOf(from) != "" {
		return fmt.Errorf("%w: %q is itself a sub-ticket, and sub-tickets go one level deep", apperrs.ErrConflict, parent.Title)
	}
	return nil
}

// RunChildCap is how many sub-tickets one ticket may hold when ctx's caller adds one: MaxRunChildren for a run held to a
// narrowed toolset, none (0) for anyone else.
func RunChildCap(ctx context.Context) int {
	actor, _ := identity.ActorFromCtx(ctx)
	if mcptool.Toolset(actor.Toolset).Narrowed() {
		return MaxRunChildren
	}
	return 0
}

// checkNewChild holds a ticket filed with a parent to the same rules SetParent applies; a new ticket has no children.
func (s *Service) checkNewChild(ctx context.Context, projectID, parentID string) error {
	if parentID == "" {
		return nil
	}
	parent, err := s.load(ctx, parentID, permissions.TicketsWrite)
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w: parent ticket %s does not exist", apperrs.ErrInvalid, parentID)
	}
	if err != nil {
		return err
	}
	return s.canParent(ctx, projectID, parent)
}

func parentOf(from []LinkEnd) string {
	for _, e := range from {
		if e.Kind == LinkParent && e.Ticket != nil {
			return e.Ticket.ID
		}
	}
	return ""
}

func hasChildren(to []LinkEnd) bool {
	for _, e := range to {
		if e.Kind == LinkParent {
			return true
		}
	}
	return false
}

// SubProgress maps each parent the caller may read to how many of its sub-tickets are done, for the board's chip.
func (s *Service) SubProgress(ctx context.Context) (map[string]SubProgress, error) {
	scope, err := s.readScope(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.repo.SubProgress(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("list sub-ticket progress: %w", err)
	}
	return out, nil
}

// movedTicket is workspace's ticket.project_changed payload, declared consumer-side (ADR 0017).
type movedTicket struct {
	TicketID string `json:"ticket_id"`
}

// HandleProjectChanged is registered on ticket.project_changed: a ticket that left its project leaves its parent and
// its sub-tickets behind, since a sub-ticket lives in its parent's project.
func (s *Service) HandleProjectChanged(ctx context.Context, ev eventbus.Event) error {
	var e movedTicket
	if err := json.Unmarshal(ev.Payload, &e); err != nil || e.TicketID == "" {
		return apperrs.Fatal(fmt.Errorf("ticket.project_changed without a ticket id: %w", err))
	}
	t, err := s.repo.GetByID(ctx, e.TicketID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperrs.Retryable(err)
	}
	from, to, err := s.repo.ListLinkEnds(ctx, t.ID)
	if err != nil {
		return apperrs.Retryable(err)
	}
	for _, e := range from {
		if e.Kind == LinkParent && e.Ticket != nil && e.Ticket.ProjectID != t.ProjectID {
			err = errors.Join(err, s.detach(ctx, t.ID, e.Ticket.ID, s.changed(ActorOf(ctx), FieldParent, e.Ticket.ID, "")))
		}
	}
	for _, e := range to {
		if e.Kind == LinkParent && e.Ticket.ProjectID != t.ProjectID {
			err = errors.Join(err, s.detach(ctx, e.Ticket.ID, t.ID, s.changed(ActorOf(ctx), FieldParent, t.ID, "")))
		}
	}
	if err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}
