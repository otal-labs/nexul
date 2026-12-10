package tickets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The bounds of a lease and its length when none is asked for (ADR 0260).
const (
	DefaultClaimMinutes = 30
	MaxClaimMinutes     = 24 * 60
)

// claimIdle is how long the expiry loop sleeps with no live claim; a new claim's commit wakes it sooner.
const claimIdle = 24 * time.Hour

// Claim takes the ticket for the caller for minutes under a new id, or with claimID renews the claim that id names.
// Another live claim refuses a new one, so two workers never hold one ticket, and a lapsed one is taken over; an id
// that is not the ticket's claim is refused, never adopted. The id is returned here alone, never on a ticket read, so
// only its holder can renew. It needs tickets:write and writes no history.
func (s *Service) Claim(ctx context.Context, id string, minutes int, claimID string) (*Ticket, string, error) {
	if minutes < 1 || minutes > MaxClaimMinutes {
		return nil, "", fmt.Errorf("%w: a claim lasts 1 to %d minutes", apperrs.ErrInvalid, MaxClaimMinutes)
	}
	if actor, ok := identity.ActorFromCtx(ctx); !ok || actor.ID == "" || actor.Automation != nil {
		return nil, "", fmt.Errorf("%w: only a signed-in person or their agent can claim a ticket", apperrs.ErrInvalid)
	}
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, "", fmt.Errorf("claim ticket %s: %w", id, err)
	}
	if err := s.refuseMerged(ctx, current); err != nil {
		return nil, "", fmt.Errorf("claim ticket %s: %w", id, err)
	}
	by, err := s.CallerLogin(ctx)
	if err != nil {
		return nil, "", err
	}
	now := s.now().UTC()
	until := now.Add(time.Duration(minutes) * time.Minute)
	if claimID != "" {
		return s.renewClaim(ctx, current, claimID, by, until)
	}
	claim := Claim{By: by, Until: &until}
	updated := *current
	updated.Claim = &claim
	claimID = ids.New()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicClaimed, Payload: ClaimEvent{Ticket: updated, Claim: claim, Actor: ActorOf(ctx)}}
	err = s.repo.TakeClaim(ctx, current.ID, claimID, claim, now, evt)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, "", s.claimConflict(ctx, current.ID, now)
	}
	if err != nil {
		return nil, "", fmt.Errorf("claim ticket %s: %w", id, err)
	}
	return &updated, claimID, nil
}

// renewClaim moves the lease of the claim claimID names, which by must hold; a claim since released or retaken under
// another id, or held by someone else, refuses it.
func (s *Service) renewClaim(ctx context.Context, current *Ticket, claimID, by string, until time.Time) (*Ticket, string, error) {
	if current.Claim == nil {
		return nil, "", fmt.Errorf("%w: this ticket holds no claim to renew; claim it without claim_id", apperrs.ErrConflict)
	}
	claim := Claim{By: by, Until: &until}
	updated := *current
	updated.Claim = &claim
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicClaimed, Payload: ClaimEvent{Ticket: updated, Claim: claim, Actor: ActorOf(ctx)}}
	err := s.repo.RenewClaim(ctx, current.ID, claimID, by, until, evt)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, "", fmt.Errorf("%w: claim_id is not this ticket's claim; renew with the id your claim call returned, or pick a free ticket with ticket_list ready", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, "", fmt.Errorf("renew claim on ticket %s: %w", current.ID, err)
	}
	return &updated, claimID, nil
}

// claimConflict says who holds the ticket and how to get it, read after the refused write so it names the live holder.
func (s *Service) claimConflict(ctx context.Context, id string, now time.Time) error {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil || !t.Claim.Live(now) {
		return fmt.Errorf("%w: a play is assigned to this ticket, or someone claimed it just now; trail_list with queue true shows the run, and ticket_list with ready offers free ones", apperrs.ErrConflict)
	}
	return fmt.Errorf("%w: %s claimed this ticket until %s; renew a claim you hold with the claim_id your claim call returned, or pick a free one with ticket_list ready",
		apperrs.ErrConflict, t.Claim.By, t.Claim.Until.Format(time.RFC3339))
}

// ReleaseClaim frees the ticket from its claim, live or lapsed. Anyone who may change the ticket may, so a person can
// free work a stopped agent held; a ticket held by nobody is returned unchanged.
func (s *Service) ReleaseClaim(ctx context.Context, id string) (*Ticket, error) {
	current, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("release claim on ticket %s: %w", id, err)
	}
	if current.Claim == nil {
		return current, nil
	}
	updated := *current
	updated.Claim = nil
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicClaimReleased, Payload: ClaimEvent{Ticket: updated, Claim: *current.Claim, Actor: ActorOf(ctx)}}
	released, err := s.repo.ReleaseClaim(ctx, current.ID, evt)
	if err != nil {
		return nil, fmt.Errorf("release claim on ticket %s: %w", id, err)
	}
	if !released {
		// A racing release or lapse got there first; what the ticket holds now is the answer.
		return s.repo.GetByID(ctx, current.ID)
	}
	return &updated, nil
}

// LapseClaims ends every claim due by now, publishing ticket.claim_expired once for each, and returns how long until
// the next live claim lapses. A lapse changes nothing else on the ticket, so no auto play starts from it.
func (s *Service) LapseClaims(ctx context.Context) (time.Duration, error) {
	now := s.now().UTC()
	if _, err := s.repo.LapseClaims(ctx, now, func(ts []*Ticket) []eventbus.OutboxEvent {
		out := make([]eventbus.OutboxEvent, 0, len(ts))
		for _, t := range ts {
			if t.Claim == nil {
				continue
			}
			out = append(out, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicClaimExpired, Payload: ClaimEvent{Ticket: *t, Claim: *t.Claim}})
		}
		return out
	}); err != nil {
		return 0, fmt.Errorf("lapse claims: %w", err)
	}
	next, ok, err := s.repo.NextClaimDeadline(ctx)
	if err != nil {
		return 0, fmt.Errorf("next claim deadline: %w", err)
	}
	if !ok {
		return claimIdle, nil
	}
	return max(next.Sub(now), 0), nil
}

// RunClaimExpiry lapses claims as they fall due: it sleeps until the next deadline and wakes early on a ticket commit,
// which may have taken or renewed one. It never polls.
func (s *Service) RunClaimExpiry(ctx context.Context, wake func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := wake()
		wait, err := s.LapseClaims(ctx)
		if err != nil {
			logger.Error("lapse ticket claims", "error", err)
			wait = time.Minute
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-committed:
		case <-timer.C:
		}
		timer.Stop()
	}
}
