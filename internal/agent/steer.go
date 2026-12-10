package agent

import (
	"cmp"
	"context"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
)

// steerRefusal is why a steer-only turn may not open, "" for any other turn or one that may: it reaches only a run on
// its starter's own computer, on the orchestrator that can promote a queued message and stop just that message, beside
// a turn under way opened under its own held-to list (ADR 0273).
func (s *Service) steerRefusal(conversationID, viaUserID string, computer pairing.Computer, turn *activeTurn) string {
	if !turn.steer {
		return ""
	}
	if computer.UserID != viaUserID {
		return "a steer reaches only a run on its starter's own computer"
	}
	if computer.Kind != harness.KindT3CodeV2 {
		return "T3 Code on " + computer.Name + " takes a steer only on its newer orchestrator"
	}
	under, ok := s.steerTarget(conversationID, turn)
	if !ok {
		return "nothing is under way on this run to take the steer"
	}
	// The run's own instance and model, so queuing the steer switches nothing on the running thread.
	turn.target.Provider, turn.target.Model, turn.target.ModelOptions = under.Provider, under.Model, under.ModelOptions
	return ""
}

// drainSteer reads a steer-only turn to its end. Queued behind the turn under way, it is promoted into it while allow
// still says so; refused, silent, or seen running as a turn of its own, it is stopped. Done means delivered.
func (s *Service) drainSteer(ctx context.Context, conversationID string, turn *activeTurn, updates <-chan harness.Update, window *silenceWindow, allow func() bool) harness.TurnResult {
	d := &steerDrain{s: s, ctx: ctx, conversationID: conversationID, turn: turn, allow: allow}
	var term *harness.TurnResult
	for {
		u, end, ok := window.receive(ctx, updates)
		if end != nil && !d.steered {
			d.drop("the run did not take it in time")
		}
		if end != nil || !ok {
			break
		}
		if u.Terminal != nil {
			term = u.Terminal
			continue
		}
		d.take(u)
	}
	if d.steered && term != nil && term.State == harness.TurnDone {
		return *term
	}
	return harness.TurnResult{State: harness.TurnError, LastError: cmp.Or(d.dropped, "the run did not take it")}
}

// steerDrain is one steer-only turn as drainSteer reads it: promoted once, or dropped once with why.
type steerDrain struct {
	s              *Service
	ctx            context.Context
	conversationID string
	turn           *activeTurn
	allow          func() bool
	steered        bool
	dropped        string
}

func (d *steerDrain) take(u harness.Update) {
	switch {
	case d.steered || d.dropped != "":
	case u.Queued != nil && *u.Queued:
		d.promote()
	case ranOnItsOwn(u):
		d.drop("the run had ended")
	}
}

// promote hands the queued steer to the turn under way if allow still says so, else drops it.
func (d *steerDrain) promote() {
	if !d.allow() {
		d.drop("dropped before it reached the run")
		return
	}
	d.s.mu.Lock()
	target := d.turn.target
	d.s.mu.Unlock()
	d.steered = d.s.steerQueued(d.ctx, d.conversationID, d.turn, target)
	if !d.steered {
		d.drop("the run did not take it")
	}
}

func (d *steerDrain) drop(reason string) {
	if d.dropped != "" {
		return
	}
	d.dropped = reason
	d.s.stopSteer(d.ctx, d.conversationID, d.turn)
}

// ranOnItsOwn is an update only a turn running as its own run sends; a queued or steered message sends none of them.
func ranOnItsOwn(u harness.Update) bool {
	return u.Snapshot != nil || u.Question != nil || u.Secret != nil || u.Handoff != nil || u.Approval != nil ||
		(u.Activity != nil && u.Activity.Kind != harness.ActivityNote)
}

// stopIfQueued cancels a turn's own message still waiting in the harness's queue as the turn ends without it, which
// would otherwise outlive its turn, naming an instance and a token already gone.
func (s *Service) stopIfQueued(ctx context.Context, conversationID string, turn *activeTurn) {
	s.mu.Lock()
	queued := turn.queued
	s.mu.Unlock()
	if queued {
		s.stopSteer(ctx, conversationID, turn)
	}
}

// stopSteer stops a turn's own message by its turn id, never the run it was meant for.
func (s *Service) stopSteer(ctx context.Context, conversationID string, turn *activeTurn) {
	s.mu.Lock()
	target := turn.target
	s.mu.Unlock()
	if target.TurnID == "" {
		return
	}
	target.OnlyTurn = true
	// A context of its own: the turn's may already be cancelled, and the stop must still go out.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), steerWithin)
	defer cancel()
	if err := turn.client.Interrupt(ctx, target); err != nil {
		s.log.Warn("agent: stop a dropped steer failed", "conversation", conversationID, "error", err)
	}
}
