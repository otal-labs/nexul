package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

const simPlay = "sim-play"

// simTurns are the turns the fake harness has started and not yet ended.
type simTurns struct {
	mu   sync.Mutex
	open []chan harness.Update
	n    int
}

func (s *simTurns) start() (string, chan harness.Update) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	ch := make(chan harness.Update, 4)
	s.open = append(s.open, ch)
	return fmt.Sprintf("sim-thread-%d", s.n), ch
}

// end finishes the n-th open turn as state, reporting false when none is open.
func (s *simTurns) end(n int, state harness.TurnState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.open) == 0 {
		return false
	}
	i := n % len(s.open)
	ch := s.open[i]
	s.open = append(s.open[:i], s.open[i+1:]...)
	ch <- harness.Update{Terminal: &harness.TurnResult{State: state}}
	close(ch)
	return true
}

// fakeHarness swaps every harness kind for one whose turns the simulation ends, so a run goes on until a step ends it.
func (w *simWorld) fakeHarness() {
	w.turns = &simTurns{}
	client := &harnesstest.Client{
		KindValue: harness.KindT3CodeV2,
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider", Models: []harness.ProviderModel{{Slug: "model-a", IsDefault: true}}}}, nil
		},
		ListProjectsFn: func(context.Context, harness.Session) ([]harness.Project, error) {
			return []harness.Project{{ID: "checkout-a", Title: "A"}}, nil
		},
		StartTurnFn: func(_ context.Context, _ harness.Target, _ string, prompts harness.TurnPrompts) (harness.StartResult, error) {
			w.checkFenced(prompts)
			id, updates := w.turns.start()
			return harness.StartResult{SessionID: id, Updates: updates, PromptSent: true}, nil
		},
	}
	for kind := range w.svc.harnesses {
		w.svc.harnesses[kind] = client
	}
}

// seedPlays pairs a ready computer for each member who may run plays and adds the one ticket play the cast runs.
func (w *simWorld) seedPlays() {
	t, ctx := w.t, w.ctx
	now := time.Now().UTC()
	sealed, err := crypto.Encrypt(w.key, []byte("sim-token"))
	require.NoError(t, err)
	for _, user := range []string{w.actors[0].actor.ID, w.actors[1].actor.ID, w.actors[2].actor.ID} {
		id := "computer-" + user
		require.NoError(t, w.store.Pairing.CreateComputer(ctx, pairing.Computer{ID: id, UserID: user, Name: "Laptop", Kind: harness.KindT3CodeV2, ServerURL: "https://example.com",
			BearerToken: sealed, TokenExpiresAt: now.Add(1000 * 24 * time.Hour), CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, w.store.Pairing.SetSetupConfirmedAt(ctx, user, id, &now, eventbus.OutboxEvent{ID: "sim-setup-" + user, Topic: "test.setup", Payload: map[string]string{"computer_id": id}}))
		require.NoError(t, w.store.Pairing.SaveProviderSetup(ctx, id, pairing.ProviderSetup{Provider: "provider", ConfirmedAt: &now}, now,
			eventbus.OutboxEvent{ID: "sim-provider-" + user, Topic: "test.setup", Payload: map[string]string{"computer_id": id}}))
		_, err := w.svc.pairingSvc.SetDefaults(ctx, user, pairing.Defaults{Provider: "provider", StartIn: pairing.StartInFolder})
		require.NoError(t, err)
		_, err = w.svc.pairingSvc.SetProjectLink(ctx, user, w.project, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: id, HarnessProjectID: "checkout-a"}}, Provider: "provider", Model: "model-a", StartIn: pairing.StartInFolder})
		require.NoError(t, err)
	}
	stage := plays.StageBacklog
	require.NoError(t, w.store.Plays.Create(ctx, &plays.Play{ShowWhenStage: &stage, ID: simPlay, WorkspaceID: w.workspace, Label: "Build", Type: plays.TypeTicket,
		Instructions: "Build the ticket.", Enabled: true, CreatedAt: now, UpdatedAt: now}, plays.Revision{}))
}

// agentOn reports from the queue itself whether an assigned run waits on the ticket or any run is being dispatched
// there: the model does not predict when the dispatcher takes a row, only what must hold around it.
func (w *simWorld) agentOn(ticketID string) bool {
	var n int
	err := w.db.QueryRow(`SELECT COUNT(*) FROM play_queue WHERE target_type = 'ticket' AND target_id = ?
		AND (status = 'dispatching' OR status = 'queued' AND moment = 'ticket.assigned')`, ticketID).Scan(&n)
	if err != nil {
		w.violate("the store answers", "read the queue: %v", err)
	}
	return n > 0
}

// waiting reports whether any run waits in the queue for the ticket.
func (w *simWorld) waiting(ticketID string) bool {
	var n int
	err := w.db.QueryRow(`SELECT COUNT(*) FROM play_queue WHERE target_type = 'ticket' AND target_id = ? AND status IN ('queued', 'dispatching')`, ticketID).Scan(&n)
	if err != nil {
		w.violate("the store answers", "read the queue: %v", err)
	}
	return n > 0
}

// running reports whether a run is going on the ticket.
func (w *simWorld) running(ticketID string) bool {
	var n int
	err := w.db.QueryRow(`SELECT COUNT(*) FROM play_trails WHERE target_type = 'ticket' AND target_id = ? AND state IN ('starting', 'running', 'waiting')`, ticketID).Scan(&n)
	if err != nil {
		w.violate("the store answers", "read the trails: %v", err)
	}
	return n > 0
}

var simPlayOps = []simOpDef{
	{kind: "play.assign", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		held, busy := t.claimID != "", w.waiting(t.id) || w.running(t.id)
		_, err := w.svc.playsRunner.AssignPlay(w.as(a), simPlay, t.id, plays.ViaWeb)
		w.classified("assign a play", err)
		switch {
		case a.actor.Automation != nil:
			w.expect(errors.Is(err, apperrs.ErrForbidden), "an automation never assigns a play", "%s got %v", a.name, err)
		case len(a.actor.Projects) > 0, !w.m.can(a, permissions.TicketsRead, t.project) || !w.m.can(a, permissions.PlaysRun, t.project):
			w.expect(simRefused(err), "assigning needs the ticket and plays:run", "%s got %v", a.name, err)
		case w.m.strangerEver(t) && !a.person():
			w.expect(err != nil || !w.m.strangerWrote(t), "only a person on their own device starts a play on a stranger's ticket", "%s assigned on %s", a.name, t.id)
		case held:
			w.expect(errors.Is(err, apperrs.ErrConflict), "a claimed ticket takes no assignment", "%s assigned %s, which is held: %v", a.name, t.id, err)
		case !busy:
			w.expect(err == nil, "a free ticket takes an assignment", "%s on %s: %v", a.name, t.id, err)
		}
	}},
	{kind: "play.run", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		busy := w.running(t.id)
		_, err := w.svc.playsRunner.Run(w.as(a), plays.RunInput{PlayID: simPlay, TargetType: plays.TargetTicket, TargetID: t.id, Via: plays.ViaWeb})
		var refusal *plays.HarnessRefusal
		if !errors.As(err, &refusal) {
			w.classified("run a play", err)
		}
		switch {
		case a.actor.Automation != nil:
			w.expect(errors.Is(err, apperrs.ErrForbidden), "an automation never presses a play", "%s got %v", a.name, err)
		case len(a.actor.Projects) > 0, !w.m.can(a, permissions.TicketsRead, t.project) || !w.m.can(a, permissions.PlaysRun, t.project):
			w.expect(simRefused(err), "running needs the ticket and plays:run", "%s got %v", a.name, err)
		case w.m.strangerEver(t) && !a.person():
			w.expect(err != nil || !w.m.strangerWrote(t), "only a person on their own device starts a play on a stranger's ticket", "%s ran on %s", a.name, t.id)
		case busy:
			w.expect(err != nil, "a ticket takes one run at a time", "%s started a second run on %s", a.name, t.id)
		}
	}},
	{kind: "play.finish", weight: 6, run: func(w *simWorld, _ simActor, op simOp) {
		states := []harness.TurnState{harness.TurnDone, harness.TurnDone, harness.TurnInterrupted}
		w.turns.end(op.A, states[op.B%len(states)])
	}},
	{kind: "play.unassign", weight: 2, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		var id string
		if err := w.db.QueryRow(`SELECT id FROM play_queue WHERE target_id = ? AND status = 'queued' LIMIT 1`, t.id).Scan(&id); err != nil {
			return
		}
		_, err := w.svc.playsRunner.CancelQueued(w.as(a), id)
		w.classified("cancel a queued run", err)
	}},
}

// simRuleOneAgent: a ticket has one run going at most, one assignment waiting at most, and never an assignment
// waiting beside a claim.
func simRuleOneAgent(w *simWorld) {
	for rule, query := range map[string]string{
		"a ticket has at most one run going":          `SELECT target_id, COUNT(*) FROM play_trails WHERE target_type = 'ticket' AND state IN ('starting', 'running', 'waiting') GROUP BY target_id HAVING COUNT(*) > 1`,
		"a ticket has at most one assignment waiting": `SELECT target_id, COUNT(*) FROM play_queue WHERE target_type = 'ticket' AND status = 'queued' AND moment = 'ticket.assigned' GROUP BY target_id HAVING COUNT(*) > 1`,
		"a claim and a waiting assignment never share a ticket": `SELECT t.id, COUNT(*) FROM tickets t JOIN play_queue q ON q.target_type = 'ticket' AND q.target_id = t.id
			WHERE t.claim_id != '' AND q.status = 'queued' AND q.moment = 'ticket.assigned' GROUP BY t.id`,
	} {
		var id string
		var n int
		err := w.db.QueryRow(query).Scan(&id, &n)
		if err == nil && !w.old[id] {
			w.violate(rule, "ticket %s: %d", id, n)
		}
	}
}
