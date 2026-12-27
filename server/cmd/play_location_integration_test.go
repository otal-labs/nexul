package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/t3clientv2"
	"github.com/otal-labs/nexul/internal/t3rpc"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

type pausedPlayTurn struct {
	*agent.Service
	ready  chan struct{}
	resume chan struct{}
	done   chan struct{}
}

// RunTurn waits for resume on every turn; once resume is closed, later turns run straight through.
func (p *pausedPlayTurn) RunTurn(ctx context.Context, req agent.TurnRequest) {
	p.ready <- struct{}{}
	select {
	case <-p.resume:
	case <-ctx.Done():
		return
	}
	p.Service.RunTurn(ctx, req)
	p.done <- struct{}{}
}

func TestIntegration_PlayLocation_SettingsChangedBeforeRunTurn_UsesConfirmedTarget(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"changed", "unlinked", "computer removed"} {
		t.Run(change, func(t *testing.T) {
			ctx := as(uOwner)
			var got harness.Target
			client := &harnesstest.Client{ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
				return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
			}, StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
				got = target
				updates := make(chan harness.Update, 1)
				updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
				close(updates)
				return harness.StartResult{SessionID: "thread-confirmed", Updates: updates}, nil
			}}
			f, svc, runner, turn := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})

			_, err := runner.Run(ctx, plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb})
			require.NoError(t, err)
			<-turn.ready
			if change == "unlinked" {
				require.NoError(t, svc.ClearProjectLink(ctx, uOwner, f.ticket.ProjectID))
			}
			if change == "changed" {
				_, err = svc.SetProjectLink(ctx, uOwner, f.ticket.ProjectID, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: "computer", HarnessProjectID: "checkout-b"}}, Provider: "provider", Model: "model-b", StartIn: pairing.StartInFolder})
				require.NoError(t, err)
			}
			if change == "computer removed" {
				require.NoError(t, f.store.Pairing.DeleteComputer(ctx, uOwner, "computer"))
			}
			close(turn.resume)
			<-turn.done
			if change == "computer removed" {
				assert.Empty(t, got.Session.ComputerID, "a removed computer cannot use the old launch credential")
				return
			}
			assert.Equal(t, "computer", got.Session.ComputerID)
			assert.Equal(t, "checkout-a", got.ProjectID)
			assert.Equal(t, "model-a", got.Model)
			assert.Equal(t, []harness.OptionSetting{{ID: "effort", Value: "high"}}, got.ModelOptions)
			assert.True(t, got.Worktree)
		})
	}
}

func newPlayLocationFixture(t *testing.T, client *harnesstest.Client, session harness.Session, shells ...pairing.Shells) (permFixture, *pairing.Service, *plays.Runner, *pausedPlayTurn) {
	if client.KindValue == "" {
		client.KindValue = harness.KindT3CodeV2
	}
	t.Helper()
	f := newPermFixture(t)
	ctx := as(uOwner)
	now := time.Now().UTC()
	client.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "checkout-a", Title: "A"}, {ID: "checkout-b", Title: "B"}}, nil
	}
	registry := harnesstest.Registry(client)
	sealed, err := crypto.Encrypt(switchTestKey, []byte(session.BearerToken))
	require.NoError(t, err)
	require.NoError(t, f.store.Pairing.CreateComputer(ctx, pairing.Computer{ID: "computer", UserID: uOwner, Name: "Laptop", Kind: client.KindValue, ServerURL: session.ServerURL, BearerToken: sealed, TokenExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Pairing.SetSetupConfirmedAt(ctx, uOwner, "computer", &now, eventbus.OutboxEvent{ID: "setup-overall", Topic: "test.setup", Payload: map[string]string{"computer_id": "computer"}}))
	require.NoError(t, f.store.Pairing.SaveProviderSetup(ctx, "computer", pairing.ProviderSetup{Provider: "provider", ConfirmedAt: &now}, now, eventbus.OutboxEvent{ID: "setup-provider", Topic: "test.setup", Payload: map[string]string{"computer_id": "computer"}}))
	shells = append(shells, nil)
	svc := pairing.NewService(pairing.Config{Shells: shells[0], Repo: f.store.Pairing, Harnesses: registry, EncryptionKey: switchTestKey, Projects: f.svc.accessSvc,
		Instance: dnsSettingsAdapter{f.store.Settings}, RunTokens: pairingMCPTokens{auth: f.svc.authSvc}})
	_, err = svc.SetDefaults(ctx, uOwner, pairing.Defaults{Provider: "provider", StartIn: pairing.StartInFolder})
	require.NoError(t, err)
	_, err = svc.SetProjectLink(ctx, uOwner, f.ticket.ProjectID, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: "computer", HarnessProjectID: "checkout-a"}}, Provider: "provider", Model: "model-a", ModelOptions: []harness.OptionSetting{{ID: "effort", Value: "high"}}, StartIn: pairing.StartInWorktree})
	require.NoError(t, err)
	turn := &pausedPlayTurn{Service: agent.NewService(agent.Config{Live: noopPublisher{}, Conversations: agentConversations{svc: f.svc.chatSvc}, Targets: svc, Harnesses: registry, Tickets: agentTicketReader{svc: f.svc.ticketsSvc, projects: f.store.Projects, statuses: f.store.Statuses}}), ready: make(chan struct{}, 4), resume: make(chan struct{}), done: make(chan struct{}, 4)}
	stage := plays.StageBacklog
	play := &plays.Play{ShowWhenStage: &stage, ID: "play-location", WorkspaceID: wsDefault, Label: "Run", Type: plays.TypeTicket, Instructions: "Complete the ticket", Enabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, f.store.Plays.Create(ctx, play, plays.Revision{}))
	runner := plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Perm: f.svc.accessSvc, Targets: playsTargetReader{tickets: f.svc.ticketsSvc, workspace: f.svc.workspaceSvc}, Projects: playsProjectLookup{memoriesProjectLookup{projects: f.store.Projects}}, Harness: playsHarnessResolver{svc: svc}, Memories: playsMemoryReader{svc: f.svc.memoriesSvc}, Threads: playsThreads{svc: f.svc.chatSvc}, Turns: turn})
	return f, svc, runner, turn
}

func TestIntegration_PlayLocation_FailedChangeReopened_RetryLeavesTheOldThread(t *testing.T) {
	t.Parallel()
	rpc := t3rpctest.New(t)
	rpc.Protocol = 2
	h := t3clientv2.NewHarness(t3rpc.Options{HTTPClient: rpc.Client(), RPCTimeout: 5 * time.Second})
	var offline atomic.Bool
	client := &harnesstest.Client{ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
		if offline.Load() {
			return nil, errors.New("offline")
		}
		return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider", Models: []harness.ProviderModel{{Slug: "model-a", IsDefault: true}}}}, nil
	}, StartTurnFn: h.StartTurn}
	f, svc, runner, turn := newPlayLocationFixture(t, client, rpc.Session())
	ctx := as(uOwner)
	conv, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, wsDefault, f.ticket.ID, uOwner)
	require.NoError(t, err)
	require.NoError(t, f.svc.chatSvc.SetAgentThread(ctx, conv.ID, "thread-checkout-a"))
	in := plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb, ComputerID: "computer", HarnessProjectID: "checkout-b", Model: "model-a"}
	offline.Store(true)
	_, err = runner.Run(ctx, in)
	var refusal *plays.HarnessRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, string(pairing.ReasonOffline), refusal.Reason)
	link, err := svc.GetProjectLink(ctx, uOwner, f.ticket.ProjectID)
	require.NoError(t, err)
	assert.Equal(t, []pairing.Checkout{{ComputerID: "computer", HarnessProjectID: "checkout-b"}}, link.Checkouts, "the pick is remembered once the computer lists it")
	require.NoError(t, f.svc.chatSvc.SetAgentThread(ctx, conv.ID, "thread-checkout-a"))
	offline.Store(false)
	in.ComputerID, in.HarnessProjectID = "", ""
	_, err = runner.Run(ctx, in)
	require.NoError(t, err)
	<-turn.ready
	close(turn.resume)
	old := t3rpctest.WaitFor(t, rpc.Subscribed, "old thread snapshot")
	snapshot := func(project string) map[string]any {
		return map[string]any{"kind": "snapshot", "snapshotSequence": 1, "projection": map[string]any{"thread": map[string]any{"projectId": project, "runtimeMode": "full-access", "modelSelection": map[string]any{"instanceId": "provider", "model": "model-a"}}}}
	}
	rpc.Write(t3rpctest.Chunk(old, snapshot("checkout-a")))
	create := t3rpctest.WaitFor(t, rpc.Dispatched, "first command after reopening")
	require.Equal(t, "thread.create", create["type"], "the first prompt must not reach the surviving checkout")
	assert.Equal(t, "checkout-b", create["projectId"])
	fresh := t3rpctest.WaitFor(t, rpc.Subscribed, "fresh thread")
	rpc.Write(t3rpctest.Chunk(fresh, snapshot("checkout-b")))
	dispatch := t3rpctest.WaitFor(t, rpc.Dispatched, "prompt")
	assert.Equal(t, create["threadId"], dispatch["threadId"])
	messageID := dispatch["messageId"]
	rpc.Write(t3rpctest.Chunk(fresh, map[string]any{"kind": "event", "sequence": 2, "event": map[string]any{"type": "run.created", "payload": map[string]any{"id": "run-1", "userMessageId": messageID, "rootNodeId": "root", "status": "running"}}}, map[string]any{"kind": "event", "sequence": 3, "event": map[string]any{"type": "run.updated", "payload": map[string]any{"id": "run-1", "userMessageId": messageID, "rootNodeId": "root", "status": "waiting"}}}))
	<-turn.done
	saved, err := f.svc.chatSvc.GetConversation(ctx, conv.ID)
	require.NoError(t, err)
	assert.Equal(t, create["threadId"], saved.AgentThreadID)
}

// recordingTurns answers every turn on threadID, the first with a question when ask is set, and keeps each target.
type recordingTurns struct {
	mu       sync.Mutex
	threadID string
	ask      bool
	targets  []harness.Target
}

func (r *recordingTurns) client() *harnesstest.Client {
	return &harnesstest.Client{ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
	}, StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.targets = append(r.targets, target)
		updates := make(chan harness.Update, 2)
		if r.ask && len(r.targets) == 1 {
			updates <- harness.Update{Question: &harness.Question{RequestID: "req-1", Questions: []harness.QuestionItem{{ID: "q1", Text: "Keep going?"}}}}
		}
		updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(updates)
		return harness.StartResult{SessionID: r.threadID, Updates: updates}, nil
	}}
}

func (r *recordingTurns) last() harness.Target {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.targets[len(r.targets)-1]
}

func TestIntegration_PlayLocation_LinkChangedWhileARunWaits_TheAnswerGoesToTheRunsThread(t *testing.T) {
	t.Parallel()
	ctx := as(uOwner)
	turns := &recordingTurns{threadID: "thread-checkout-a", ask: true}
	f, svc, runner, turn := newPlayLocationFixture(t, turns.client(), harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	close(turn.resume)

	trail, err := runner.Run(ctx, plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb})
	require.NoError(t, err)
	<-turn.done
	waiting, err := f.store.PlayTrails.GetTrail(ctx, trail.ID)
	require.NoError(t, err)
	require.Equal(t, plays.TrailWaiting, waiting.State)

	_, err = svc.SetProjectLink(ctx, uOwner, f.ticket.ProjectID, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: "computer", HarnessProjectID: "checkout-b"}}, Provider: "provider", Model: "model-b", StartIn: pairing.StartInFolder})
	require.NoError(t, err)
	_, err = runner.Answer(identitytest.OwnDevice(identity.WithActor(ctx, identity.Actor{ID: uOwner, Session: true})), trail.ID, "", harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Text: "Yes"}}})
	require.NoError(t, err)
	<-turn.done

	answered := turns.last()
	assert.Equal(t, "thread-checkout-a", answered.SessionID, "the answer goes to the thread that asked")
	assert.Equal(t, "checkout-a", answered.ProjectID, "the run stays where it was started, whatever the link says now")
	assert.True(t, answered.Worktree)
}

func TestIntegration_PlayLocation_ChangeBackToTheSameLocation_KeepsTheThread(t *testing.T) {
	t.Parallel()
	ctx := as(uOwner)
	turns := &recordingTurns{threadID: "thread-checkout-a"}
	f, _, runner, turn := newPlayLocationFixture(t, turns.client(), harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	close(turn.resume)
	conv, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, wsDefault, f.ticket.ID, uOwner)
	require.NoError(t, err)
	require.NoError(t, f.svc.chatSvc.SetAgentThread(ctx, conv.ID, "thread-checkout-a"))

	_, err = runner.Run(ctx, plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb, ComputerID: "computer", HarnessProjectID: "checkout-a"})
	require.NoError(t, err)
	<-turn.done

	assert.Equal(t, "thread-checkout-a", turns.last().SessionID, "picking the linked location again is no reason for a new thread")
}

// TestIntegration_PlayLocation_ThePlaysOwnModelReachesTheAgentAheadOfTheProjects walks the whole order's top: the
// project's model without a play's, then the play's, then the press's (ADR 0609).
func TestIntegration_PlayLocation_ThePlaysOwnModelReachesTheAgentAheadOfTheProjects(t *testing.T) {
	t.Parallel()
	ctx := as(uOwner)
	medium := []harness.OptionSetting{{ID: "effort", Value: "medium"}}
	turns := &recordingTurns{threadID: "thread-checkout-a"}
	f, _, runner, turn := newPlayLocationFixture(t, turns.client(), harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	close(turn.resume)
	run := func(model string) (string, []harness.OptionSetting) {
		t.Helper()
		trail, err := runner.Run(ctx, plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb, Model: model})
		require.NoError(t, err)
		<-turn.ready
		<-turn.done
		assert.Equal(t, turns.last().Model, trail.Model, "the trail names what the agent ran on")
		return trail.Model, turns.last().ModelOptions
	}

	model, options := run("")
	assert.Equal(t, []any{"model-a", []harness.OptionSetting{{ID: "effort", Value: "high"}}}, []any{model, options}, "the project's")

	play, err := f.store.Plays.Get(ctx, "play-location")
	require.NoError(t, err)
	play.Model = &plays.ModelPick{Provider: "provider", Model: "model-play", Options: medium}
	require.NoError(t, f.store.Plays.Update(ctx, play, plays.Revision{}))
	model, options = run("")
	assert.Equal(t, []any{"model-play", medium}, []any{model, options}, "the play's")

	model, options = run("model-press")
	assert.Equal(t, "model-press", model)
	assert.Empty(t, options, "neither the play's effort nor the project's goes to the press's model")
}
