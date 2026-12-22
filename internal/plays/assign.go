package plays

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// AssignPlay assigns a ticket play to a ticket: it queues the run as the caller, on their own computers, where the
// queue decides when it starts (ADR 0281). The caller's own earlier assignment there is replaced, and any other run
// waiting or going there refuses it, so a ticket has one agent at a time.
func (r *Runner) AssignPlay(ctx context.Context, playID, ticketID string, via Via) (*QueueItem, error) {
	return r.assign(ctx, ids.New(), playID, ticketID, via, "")
}

// assign is AssignPlay under the queue row id, with wake, the text the run is handed beside its play's instructions.
func (r *Runner) assign(ctx context.Context, id, playID, ticketID string, via Via, wake string) (*QueueItem, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	if actor.Automation != nil {
		return nil, fmt.Errorf("%w: an automation queues a play with runPlay; assigning is a person's", apperrs.ErrForbidden)
	}
	if actor.ID == "" {
		return nil, fmt.Errorf("%w: only a signed-in person assigns a play", apperrs.ErrForbidden)
	}
	if r.queue == nil {
		return nil, fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	ticketID = strings.TrimSpace(ticketID)
	play, tgt, err := r.assignable(ctx, actor.ID, playID, ticketID)
	if err != nil {
		return nil, err
	}
	own, err := r.ticketFree(ctx, actor.ID, ticketID)
	if err != nil {
		return nil, err
	}
	if own != nil && own.PlayID == play.ID {
		return own, nil
	}
	if own != nil {
		if err := r.decide(ctx, own, QueueQueued, QueueCancelled, "reassigned to "+play.Label); err != nil {
			return nil, err
		}
	}
	now := r.now().UTC()
	it := &QueueItem{
		ID: id, WorkspaceID: play.WorkspaceID, ProjectID: tgt.projectID, TargetType: TargetTicket, TargetID: ticketID,
		PlayID: play.ID, PlayLabel: play.Label, PersonID: actor.ID, RunOn: RunOnCauser, Moment: MomentTicketAssigned,
		Priority: LevelNormal, Status: QueueQueued, Via: via, QueuedAt: now, NotBefore: now, HeldTo: eventbus.HeldTo(ctx), Wake: wake,
		OwnDevice: actor.OnOwnDevice(),
	}
	queued, err := r.queue.EnqueueAssigned(ctx, it, r.queueEvent(TopicQueued, it))
	if err != nil {
		return nil, err
	}
	if !queued {
		return nil, r.raced(ctx, actor.ID, ticketID)
	}
	r.Kick()
	return it, nil
}

// assignable reads the ticket and the play as the caller and checks they may run it there; the play's show-when stage
// only places its button, so any stage takes it, as for any queued run.
func (r *Runner) assignable(ctx context.Context, actorID, playID, ticketID string) (*Play, target, error) {
	playID = strings.TrimSpace(playID)
	if playID == "" || ticketID == "" {
		return nil, target{}, fmt.Errorf("%w: play id and ticket id are required", apperrs.ErrInvalid)
	}
	play, err := r.plays.Get(ctx, playID)
	if err != nil {
		return nil, target{}, fmt.Errorf("get play %s: %w", playID, err)
	}
	if play.Type != TypeTicket {
		return nil, target{}, fmt.Errorf("%w: %q is a %s play; only a ticket play is assigned to a ticket", apperrs.ErrInvalid, play.Label, play.Type)
	}
	tgt, err := r.readTarget(ctx, TargetTicket, ticketID)
	if err != nil {
		return nil, target{}, err
	}
	if err := r.checkPlay(ctx, actorID, play, tgt.projectID); err != nil {
		return nil, target{}, err
	}
	if err := r.refuseStrangerTicket(ctx, ticketID); err != nil {
		return nil, target{}, err
	}
	// A claim and an assignment are one notion, an agent on the ticket, so one never lands on the other.
	if tgt.claimedBy != "" {
		return nil, target{}, fmt.Errorf("%w: %s holds a claim on this ticket; release it from the ticket first (ticket_update claim_minutes 0)",
			apperrs.ErrConflict, tgt.claimedBy)
	}
	return play, tgt, nil
}

// raced names what landed on the ticket between the checks and the insert that refused the assignment.
func (r *Runner) raced(ctx context.Context, actorID, ticketID string) error {
	if _, err := r.ticketFree(ctx, actorID, ticketID); err != nil {
		return err
	}
	if tgt, err := r.readTarget(ctx, TargetTicket, ticketID); err == nil && tgt.claimedBy != "" {
		return fmt.Errorf("%w: %s claimed this ticket a moment ago; release the claim from the ticket first (ticket_update claim_minutes 0)",
			apperrs.ErrConflict, tgt.claimedBy)
	}
	return fmt.Errorf("%w: another agent took this ticket a moment ago; try again", apperrs.ErrConflict)
}

// ticketFree refuses a ticket another run is going or waiting on, naming it and the way out; it returns the caller's
// own assignment waiting there, which a new one replaces.
func (r *Runner) ticketFree(ctx context.Context, actorID, ticketID string) (*QueueItem, error) {
	trails, err := r.trails.ListTrailsByTarget(ctx, TargetTicket, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list the trails of ticket %s: %w", ticketID, err)
	}
	for _, t := range trails {
		if t.State.Active() {
			return nil, fmt.Errorf("%w: %s is running on this ticket as %s; stop it or let it finish, then assign again",
				apperrs.ErrConflict, t.PlayLabel, r.login(ctx, t.StarterID))
		}
	}
	if r.attempts != nil {
		left, err := r.attempts.LeftOn(ctx, ticketID)
		if err != nil {
			return nil, err
		}
		if left {
			return nil, ErrAttemptsGoing
		}
	}
	items, err := r.queue.ListQueueByTarget(ctx, TargetTicket, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list the queue of ticket %s: %w", ticketID, err)
	}
	var own *QueueItem
	for _, it := range items {
		if it.Status != QueueQueued && it.Status != QueueDispatching {
			continue
		}
		if it.Status == QueueQueued && it.Moment == MomentTicketAssigned && it.PersonID == actorID && it.AttemptsID == "" {
			own = it
			continue
		}
		return nil, fmt.Errorf("%w: %s is already queued on this ticket for %s; cancel it from the ticket's queue first",
			apperrs.ErrConflict, it.PlayLabel, r.login(ctx, it.PersonID))
	}
	return own, nil
}
