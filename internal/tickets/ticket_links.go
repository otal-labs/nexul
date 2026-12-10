package tickets

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Links returns both directions of a ticket's found-in, blocked-by and parent links, and its merges.
func (s *Service) Links(ctx context.Context, id string) (*LinkSet, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if _, err := s.load(ctx, id, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("list links for ticket %s: %w", id, err)
	}
	from, to, err := s.repo.ListLinkEnds(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list links for ticket %s: %w", id, err)
	}
	if from, err = s.readableEnds(ctx, from); err != nil {
		return nil, fmt.Errorf("list links for ticket %s: %w", id, err)
	}
	if to, err = s.readableEnds(ctx, to); err != nil {
		return nil, fmt.Errorf("list links for ticket %s: %w", id, err)
	}
	return buildLinkSet(from, to), nil
}

// readableEnds drops links to tickets the caller may not read: a link is data, never a grant (ADR 0023).
func (s *Service) readableEnds(ctx context.Context, ends []LinkEnd) ([]LinkEnd, error) {
	return permissions.Filter(ends, func(e LinkEnd) string {
		if e.Ticket == nil {
			return ""
		}
		return e.Ticket.ProjectID
	}, func(projectID string) error {
		if projectID == "" {
			return nil
		}
		return s.require(ctx, projectID, permissions.TicketsRead)
	})
}

func buildLinkSet(from, to []LinkEnd) *LinkSet {
	set := &LinkSet{BugsFound: []LinkedTicket{}, BlockedBy: []LinkedTicket{}, Blocks: []LinkedTicket{}, Children: []LinkedTicket{}, MergedFrom: []LinkedTicket{}}
	for _, e := range from {
		if e.Kind == LinkMergedInto {
			set.MergedInto = e.Ticket
			continue
		}
		if e.Kind == LinkMergeProposed {
			set.MergeProposedInto = e.Ticket
			continue
		}
		if e.Kind == LinkParent {
			set.Parent = e.Ticket
			continue
		}
		if e.Kind == LinkFoundIn {
			set.FoundIn = e.Ticket
			set.OriginUnknown = e.Ticket == nil
			continue
		}
		if e.Kind == LinkBlockedBy && e.Ticket != nil {
			set.BlockedBy = append(set.BlockedBy, *e.Ticket)
			set.Blocked = set.Blocked || !e.Ticket.Cleared()
		}
	}
	for _, e := range to {
		if e.Ticket == nil {
			continue
		}
		if e.Kind == LinkFoundIn {
			set.BugsFound = append(set.BugsFound, *e.Ticket)
			continue
		}
		if e.Kind == LinkParent {
			set.Children = append(set.Children, *e.Ticket)
			continue
		}
		if e.Kind == LinkMergedInto {
			set.MergedFrom = append(set.MergedFrom, *e.Ticket)
			continue
		}
		if e.Kind == LinkBlockedBy {
			set.Blocks = append(set.Blocks, *e.Ticket)
		}
	}
	return set
}

// SetFoundIn records the ticket a bug was found in, or marks its origin unknown; it replaces any earlier found-in.
func (s *Service) SetFoundIn(ctx context.Context, id, originID string, originUnknown bool) (*LinkSet, error) {
	id, originID = strings.TrimSpace(id), strings.TrimSpace(originID)
	if err := validateFoundIn(id, originID, originUnknown); err != nil {
		return nil, err
	}
	if _, err := s.load(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("set found-in on ticket %s: %w", id, err)
	}
	if err := s.mustRead(ctx, originID); err != nil {
		return nil, fmt.Errorf("set found-in on ticket %s: %w", id, err)
	}
	current, held, err := s.foundIn(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("set found-in on ticket %s: %w", id, err)
	}
	if held && current == originID {
		return s.Links(ctx, id)
	}
	link := TicketLink{TicketID: id, Kind: LinkFoundIn, TargetID: originID, CreatedAt: s.now().UTC()}
	var evts []eventbus.OutboxEvent
	if held {
		evts = append(evts, linkEvent(TopicLinkDeleted, TicketLink{TicketID: id, Kind: LinkFoundIn, TargetID: current, CreatedAt: link.CreatedAt}))
	}
	evts = append(evts, linkEvent(TopicLinkCreated, link))
	changes := s.changed(ActorOf(ctx), FieldFoundIn, foundInShown(current, held), foundInShown(originID, true))
	if err := s.repo.PutLink(ctx, link, changes, evts...); err != nil {
		return nil, fmt.Errorf("set found-in on ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

func validateFoundIn(id, originID string, originUnknown bool) error {
	if id == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if originID == "" && !originUnknown {
		return fmt.Errorf("%w: origin_id is required unless the origin is marked unknown", apperrs.ErrInvalid)
	}
	if originID != "" && originUnknown {
		return fmt.Errorf("%w: give an origin_id or mark the origin unknown, not both", apperrs.ErrInvalid)
	}
	if originID == id {
		return fmt.Errorf("%w: a ticket cannot be found in itself", apperrs.ErrInvalid)
	}
	return nil
}

// RemoveFoundIn drops a ticket's found-in link or origin-unknown marker; removing a missing one is a no-op.
func (s *Service) RemoveFoundIn(ctx context.Context, id string) (*LinkSet, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if _, err := s.load(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("remove found-in from ticket %s: %w", id, err)
	}
	current, held, err := s.foundIn(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("remove found-in from ticket %s: %w", id, err)
	}
	if !held {
		return s.Links(ctx, id)
	}
	link := TicketLink{TicketID: id, Kind: LinkFoundIn, TargetID: current, CreatedAt: s.now().UTC()}
	changes := s.changed(ActorOf(ctx), FieldFoundIn, foundInShown(current, held), "")
	if _, err := s.repo.DeleteLink(ctx, link, nil, changes, linkEvent(TopicLinkDeleted, link)); err != nil {
		return nil, fmt.Errorf("remove found-in from ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

// foundIn reports the origin a ticket's found-in link points at ("" when unknown) and whether it holds one.
func (s *Service) foundIn(ctx context.Context, id string) (string, bool, error) {
	from, _, err := s.repo.ListLinkEnds(ctx, id)
	if err != nil {
		return "", false, err
	}
	for _, e := range from {
		if e.Kind != LinkFoundIn {
			continue
		}
		if e.Ticket == nil {
			return "", true, nil
		}
		return e.Ticket.ID, true, nil
	}
	return "", false, nil
}

// AddBlocker records that a ticket waits on another merging or reaching done, in any project of its workspace; it refuses a cycle
// but never gates a status move.
func (s *Service) AddBlocker(ctx context.Context, id, blockerID string) (*LinkSet, error) {
	id, blockerID = strings.TrimSpace(id), strings.TrimSpace(blockerID)
	if id == "" || blockerID == "" {
		return nil, fmt.Errorf("%w: id and blocker_id are required", apperrs.ErrInvalid)
	}
	if id == blockerID {
		return nil, fmt.Errorf("%w: a ticket cannot be blocked by itself", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	blocker, err := s.load(ctx, blockerID, permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	same, err := s.repo.SameWorkspace(ctx, t.ProjectID, blocker.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	if !same {
		return nil, fmt.Errorf("%w: %q is in another workspace, a blocker must share the ticket's workspace", apperrs.ErrInvalid, blocker.Title)
	}
	existing, err := s.repo.BlockerIDs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	for _, b := range existing {
		if b == blockerID {
			return s.Links(ctx, id)
		}
	}
	// ponytail: checked before the write, not inside it; two opposite links added in the same instant could both pass.
	cycle, err := s.waitsOn(ctx, blockerID, id)
	if err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	if cycle {
		return nil, fmt.Errorf("%w: that would form a cycle, %q already waits on %q directly or through other tickets", apperrs.ErrConflict, blocker.Title, t.Title)
	}
	link := TicketLink{TicketID: id, Kind: LinkBlockedBy, TargetID: blockerID, CreatedAt: s.now().UTC()}
	if err := s.repo.PutLink(ctx, link, s.changed(ActorOf(ctx), FieldBlockedBy, "", blockerID), linkEvent(TopicLinkCreated, link)); err != nil {
		return nil, fmt.Errorf("add blocker to ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

// waitsOn walks blocked-by links out from start and reports whether target is among its transitive blockers.
func (s *Service) waitsOn(ctx context.Context, start, target string) (bool, error) {
	seen := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		next, err := s.repo.BlockerIDs(ctx, queue[0])
		if err != nil {
			return false, err
		}
		queue = queue[1:]
		for _, id := range next {
			if id == target {
				return true, nil
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			queue = append(queue, id)
		}
	}
	return false, nil
}

// RemoveBlocker drops a blocked-by link; removing a missing one is a no-op.
func (s *Service) RemoveBlocker(ctx context.Context, id, blockerID string) (*LinkSet, error) {
	id, blockerID = strings.TrimSpace(id), strings.TrimSpace(blockerID)
	if id == "" || blockerID == "" {
		return nil, fmt.Errorf("%w: id and blocker_id are required", apperrs.ErrInvalid)
	}
	if _, err := s.load(ctx, id, permissions.TicketsWrite); err != nil {
		return nil, fmt.Errorf("remove blocker from ticket %s: %w", id, err)
	}
	link := TicketLink{TicketID: id, Kind: LinkBlockedBy, TargetID: blockerID, CreatedAt: s.now().UTC()}
	unblocked := unblockedEvents(blockerID, UnblockedByLinkDeleted, ActorOf(ctx))
	changes := s.changed(ActorOf(ctx), FieldBlockedBy, blockerID, "")
	if _, err := s.repo.DeleteLink(ctx, link, unblocked, changes, linkEvent(TopicLinkDeleted, link)); err != nil {
		return nil, fmt.Errorf("remove blocker from ticket %s: %w", id, err)
	}
	return s.Links(ctx, id)
}

// UnclearedBlockers maps each blocked ticket id to the blockers it still waits on, for the board's blocked icon.
func (s *Service) UnclearedBlockers(ctx context.Context) (map[string][]LinkedTicket, error) {
	out, err := s.repo.UnclearedBlockers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list uncleared blockers: %w", err)
	}
	if identity.Internal(ctx) {
		return out, nil
	}
	for id, blockers := range out {
		_, err := s.load(ctx, id, permissions.TicketsRead)
		if permissions.Refused(err) {
			delete(out, id)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list uncleared blockers: %w", err)
		}
		if out[id], err = s.readableBlockers(ctx, blockers); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// UnclearedBlockersOf maps each of ts, tickets the caller has already read, to its uncleared blockers the caller may
// read as well, without reading the rest of the instance's links.
func (s *Service) UnclearedBlockersOf(ctx context.Context, ts []*Ticket) (map[string][]LinkedTicket, error) {
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	out, err := s.repo.UnclearedBlockersOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list uncleared blockers: %w", err)
	}
	if identity.Internal(ctx) {
		return out, nil
	}
	for id, blockers := range out {
		if out[id], err = s.readableBlockers(ctx, blockers); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) readableBlockers(ctx context.Context, blockers []LinkedTicket) ([]LinkedTicket, error) {
	visible, err := permissions.Filter(blockers, func(b LinkedTicket) string { return b.ProjectID }, func(projectID string) error {
		return s.require(ctx, projectID, permissions.TicketsRead)
	})
	if err != nil {
		return nil, fmt.Errorf("list uncleared blockers: %w", err)
	}
	return visible, nil
}

// mustRead fetches a non-empty id the caller may read, so a missing ticket surfaces as ErrNotFound.
func (s *Service) mustRead(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	_, err := s.load(ctx, id, permissions.TicketsRead)
	return err
}

func linkEvent(topic string, link TicketLink) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: LinkEvent{Link: link}}
}

// foundInShown is a found-in link as a change shows it: nothing when there is none, "unknown" for an unknown origin.
func foundInShown(originID string, held bool) string {
	if held && originID == "" {
		return OriginUnknown
	}
	return originID
}
