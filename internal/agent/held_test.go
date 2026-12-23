package agent

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

// heldComputer holds every session to one rule, whose agent asks when asks is set and was refused what refused says.
type heldComputer struct {
	pairing.Repo
	asks     bool
	refused  []pairing.RuleRefusal
	released int
	scope    [2]string
}

func (c *heldComputer) RulesFor(_ context.Context, workspaceID, projectID string) ([]toolrules.Rule, error) {
	c.scope = [2]string{workspaceID, projectID}
	return []toolrules.Rule{{ID: "r1", Kind: toolrules.KindCommand, Pattern: "git push"}}, nil
}
func (c *heldComputer) RuleHook(context.Context, string) (harness.Hook, error) {
	return harness.Hook{Command: "hook"}, nil
}
func (c *heldComputer) ForgetRules(context.Context, string) error                { return nil }
func (c *heldComputer) EndRunHold(context.Context, string, string) error         { return nil }
func (c *heldComputer) HasRunHold(context.Context, string, string) (bool, error) { return false, nil }
func (c *heldComputer) HoldRules(context.Context, string, string, []toolrules.Rule, bool) error {
	return nil
}
func (c *heldComputer) LookAtRules(_ context.Context, _, _ string, seen int) (bool, []pairing.RuleRefusal, error) {
	return c.asks, append([]pairing.RuleRefusal(nil), c.refused[seen:]...), nil
}
func (c *heldComputer) ReleaseRules(context.Context, string, string) error {
	c.released++
	return nil
}
func (c *heldComputer) KeepRules(context.Context, string, []string) error           { return nil }
func (c *heldComputer) AddRunHold(context.Context, string, string, time.Time) error { return nil }
func (c *heldComputer) DeleteRunHold(context.Context, string, string) error         { return nil }

// ruledTurn runs one turn that calls a tool, and returns its steps and end.
func ruledTurn(t *testing.T, computer *heldComputer, client *fakeHarness, end harness.TurnResult) *stepObserver {
	t.Helper()
	obs := &stepObserver{}
	holds := pairing.NewService(pairing.Config{Repo: computer, Rules: computer, RuleKeeper: computer})
	conv := newFakeConversations(Conversation{ID: "conv-1", WorkspaceID: "ws-1", ProjectID: "p-1"})
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget(), holds: holds}, Harnesses: registryOf(client), Live: &fakeLive{}})
	client.startResult = harness.StartResult{SessionID: "th-1", Updates: updatesChan(
		harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, CallID: "c1", Tool: "Shell", Summary: "git push"}},
		harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolResult, CallID: "c1", Tool: "Shell", Summary: "git push" + harness.FailedSuffix}},
		harness.Update{Terminal: &end},
	)}
	client.beforeStart = func(target harness.Target) {
		assert.Equal(t, "hook", target.Hook.Command)
		require.NoError(t, target.Hold(context.Background(), "th-1"))
	}
	svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "push it", Observer: obs})
	return obs
}

type stepObserver struct {
	nopObserver
	steps []harness.Activity
	end   harness.TurnResult
}

func (o *stepObserver) OnActivity(a harness.Activity)               { o.steps = append(o.steps, a) }
func (o *stepObserver) OnFinished(end harness.TurnResult, _ string) { o.end = end }

func (o *stepObserver) notes() (out []string) {
	for _, a := range o.steps {
		if a.Tool == ruleTool {
			out = append(out, a.Summary)
		}
	}
	return out
}

func TestRunTurn_ARefusalIsAStepOfTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		computer := &heldComputer{asks: true}
		// Nothing is refused until the call failed.
		computer.refused = []pairing.RuleRefusal{{Tool: "Bash", Rule: "command git push", What: "git push origin master"}}

		obs := ruledTurn(t, computer, &fakeHarness{}, harness.TurnResult{State: harness.TurnDone, Marker: "run-1"})

		assert.Equal(t, harness.TurnDone, obs.end.State)
		assert.Equal(t, []string{"Checked against 1 rule before each tool call.", "Refused by a rule (command git push): git push origin master"}, obs.notes())
		assert.Equal(t, [2]string{"ws-1", "p-1"}, computer.scope)
		assert.Equal(t, 1, computer.released, "and the rules leave with the run")
	})
}

func TestRunTurn_AnAgentThatDoesNotAskIsStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &fakeHarness{interruptCh: make(chan struct{})}
		computer := &heldComputer{}

		obs := ruledTurn(t, computer, client, harness.TurnResult{State: harness.TurnDone, Marker: "run-1"})

		assert.Equal(t, harness.TurnError, obs.end.State)
		assert.Contains(t, obs.end.LastError, "did not check its tool calls")
		assert.Empty(t, obs.notes(), "never shown as held")
		_, open := <-client.interruptCh
		assert.False(t, open, "its agent is stopped")
		assert.Equal(t, 1, computer.released)
	})
}

func TestRunTurn_AnAgentThatMayStillBeGoingKeepsItsRules(t *testing.T) {
	for name, end := range map[string]harness.TurnResult{
		"the connection was lost": {State: harness.TurnError, LastError: "connection lost"},
		"it left work running":    {State: harness.TurnDone, Marker: "run-1", LeftRunning: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			computer := &heldComputer{asks: true}
			ruledTurn(t, computer, &fakeHarness{}, end)
			assert.Zero(t, computer.released, name)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		computer := &heldComputer{asks: true}
		ctx, stop := context.WithCancel(t.Context())
		client := &fakeHarness{startResult: harness.StartResult{SessionID: "th-1", Updates: make(chan harness.Update)}}
		client.beforeStart = func(target harness.Target) { assert.NoError(t, target.Hold(context.Background(), "th-1")) }
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", WorkspaceID: "ws-1"}), Harnesses: registryOf(client), Live: &fakeLive{},
			Targets: &fakeTargets{target: testTarget(), holds: pairing.NewService(pairing.Config{Repo: computer, Rules: computer, RuleKeeper: computer})}})
		go func() {
			time.Sleep(time.Second)
			stop()
		}()
		svc.RunTurn(ctx, TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "push it"})
		assert.Zero(t, computer.released, "Nexul stopped, and the agent goes on")
	})
}

func TestRunTurn_ARunThatSaidItWasCheckedSaysWhenItNoLongerIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		computer := &heldComputer{}
		client := &fakeHarness{watchResult: harness.StartResult{SessionID: "th-1", Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone, Marker: "run-2"}})}}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", WorkspaceID: "ws-1", ThreadID: "th-1"}), Harnesses: registryOf(client), Live: &fakeLive{},
			Targets: &fakeTargets{target: testTarget(), holds: pairing.NewService(pairing.Config{Repo: computer, Rules: computer, RuleKeeper: computer})}})
		for _, said := range []bool{true, false} {
			obs := &stepObserver{}
			svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", Watch: true, SaidChecked: said, Observer: obs})
			if !said {
				assert.Empty(t, obs.notes())
				return
			}
			require.Len(t, obs.steps, 1)
			assert.Contains(t, obs.steps[0].Summary, "is not checked")
			assert.True(t, strings.HasPrefix(obs.steps[0].CallID, RulesOffPrefix))
		}
	})
}
