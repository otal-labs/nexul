package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
)

// What starts the CallID of a run's two lines about its rules: that its calls are checked, and that they are no longer.
const (
	RulesOnPrefix  = "rules:on:"
	RulesOffPrefix = "rules:off:"
)

// ruleTool names a rule's refusal among a run's steps.
const ruleTool = "Rule"

// holdRun readies a fresh turn to be held to its workspace's and project's rules (ADR 0510), or takes up the hold on one that
// is followed again.
func (s *Service) holdRun(ctx context.Context, req TurnRequest, conv Conversation, projectID string, computer pairing.Computer, target *harness.Target) (*pairing.HeldRun, error) {
	// A steer joins a turn that is held already, or isn't.
	if req.SteerOnly != nil {
		return nil, nil
	}
	if req.Watch {
		return s.targets.ResumeHold(ctx, computer, target.SessionID)
	}
	return s.targets.HoldRun(ctx, conv.WorkspaceID, projectID, computer, target, req.Answer != nil)
}

// holdingStep says a run's calls are checked, which is said only once its agent was seen to ask.
func holdingStep(rules int, turnID string) harness.Activity {
	text := fmt.Sprintf("Checked against %d rules before each tool call.", rules)
	if rules == 1 {
		text = "Checked against 1 rule before each tool call."
	}
	return harness.Activity{Kind: harness.ActivityNote, CallID: RulesOnPrefix + turnID, Tool: ruleTool, Summary: text, At: time.Now().UTC()}
}

// uncheckedStep says a run that said its calls were checked goes on without that.
func uncheckedStep(text, turnID string) harness.Activity {
	at := time.Now().UTC()
	// A turn followed again has no id of its own, and a line under an old one's id would take its place, not the end.
	return harness.Activity{Kind: harness.ActivityNote, CallID: fmt.Sprintf("%s%s:%d", RulesOffPrefix, turnID, at.UnixMilli()), Tool: ruleTool, Summary: text, At: at}
}

// lastRefusals adds what the rules refused since the last look as the turn ends.
func (s *Service) lastRefusals(ctx context.Context, turn *activeTurn, obs Observer) {
	refused, unsure := turn.held.Last(ctx)
	for _, r := range refused {
		obs.OnActivity(refusalStep(r))
	}
	if unsure {
		obs.OnActivity(uncheckedStep("The rules were no longer on the computer when this ended, so its last calls may not have been checked.", turn.sentAs))
	}
}

// refusalStep is a call the rules stopped as a step of the run.
func refusalStep(r pairing.RuleRefusal) harness.Activity {
	text, line := "Refused by a rule: "+r.Rule, "Refused by a rule ("+r.Rule+")"
	if r.What != "" {
		text, line = text+"\n"+r.What, line+": "+r.What
	}
	return harness.Activity{Kind: harness.ActivityNote, CallID: r.ID, Tool: ruleTool, Summary: harness.Preview(line, 200), Detail: harness.CapDetail(text), At: r.At}
}

// checkRules follows one step of a turn held to rules: it adds what they refused to the run, and ends a turn they don't reach.
func (s *Service) checkRules(ctx context.Context, turn *activeTurn, a harness.Activity, obs Observer) *harness.TurnResult {
	refused, err := turn.held.Check(ctx, a)
	if n := turn.held.Holding(); n > 0 {
		obs.OnActivity(holdingStep(n, turn.sentAs))
	}
	for _, r := range refused {
		obs.OnActivity(refusalStep(r))
	}
	if err != nil {
		return s.stopUnheld(ctx, turn, err)
	}
	return nil
}

// openOnComputer readies the computer for the turn: its rules first, since they say which instance it runs on. The returned
// close undoes both, the instance before the rules, which hold its agent to its last call.
func (s *Service) openOnComputer(ctx, setupCtx context.Context, req TurnRequest, conv Conversation, projectID string, computer pairing.Computer, turn *activeTurn, obs Observer) (func(), error) {
	held, err := s.holdRun(setupCtx, req, conv, projectID, computer, &turn.target)
	if err != nil {
		s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, "Agent turn failed to start: "+err.Error())
		return nil, err
	}
	closeGuest, err := s.openSharedRun(ctx, setupCtx, req, computer, turn.client, &turn.target)
	if err != nil {
		return nil, err
	}
	turn.held = held
	if held == nil && req.SaidChecked {
		obs.OnActivity(uncheckedStep("The rules for agents are off this run now: what it does from here is not checked.", turn.sentAs))
	}
	return func() {
		closeGuest(ctx)
		held.End(ctx, turn.agentDone)
	}, nil
}

// stopUnheld stops a turn whose agent runs tools its rules don't reach, and is how the turn ended.
func (s *Service) stopUnheld(ctx context.Context, turn *activeTurn, why error) *harness.TurnResult {
	err := turn.client.Interrupt(ctx, turn.target)
	s.agentDone(turn, err == nil)
	if err != nil {
		s.log.Error("agent: stop a turn its rules don't hold", "session", turn.target.SessionID, "error", err)
		why = errors.Join(why, errors.New("it could not be stopped from here, so stop it in T3 Code"))
	}
	return &harness.TurnResult{State: harness.TurnError, LastError: why.Error()}
}

// agentDone notes whether the turn's agent is known to be done, under the lock a Stop reads the turn's fields under.
func (s *Service) agentDone(turn *activeTurn, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turn.agentDone = done
}

// neverWent is a turn that failed to open with no agent at work on it: its prompt never got there, or its session is gone.
func neverWent(req TurnRequest, turn *activeTurn, err error) bool {
	return !req.Watch && turn.opened == "" || errors.Is(err, harness.ErrSessionGone)
}
