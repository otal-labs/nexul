package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestIntegration_PlaySteer_ATeammatesSteerJoinsTheRunUnderWay crosses the runner, the agent pipeline, pairing and
// chat: once the starter lets teammates steer, a teammate's message is queued on the run's own thread on the starter's
// computer, fenced and named as theirs with no thread history beside it, and promoted into the run, which keeps going.
func TestIntegration_PlaySteer_ATeammatesSteerJoinsTheRunUnderWay(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var prompts []string
	var steered []string
	run := make(chan harness.Update, 1)
	steer := make(chan harness.Update, 2)
	client := &harnesstest.Client{
		KindValue: harness.KindT3CodeV2,
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		StartTurnFn: func(_ context.Context, _ harness.Target, _ string, p harness.TurnPrompts) (harness.StartResult, error) {
			mu.Lock()
			defer mu.Unlock()
			prompts = append(prompts, p.Incremental)
			if len(prompts) == 1 {
				return harness.StartResult{SessionID: "thread-run", TurnID: "msg-run", Updates: run}, nil
			}
			steer <- harness.Update{Queued: new(true)}
			return harness.StartResult{SessionID: "thread-run", TurnID: "msg-steer", Updates: steer}, nil
		},
		SteerFn: func(_ context.Context, target harness.Target) error {
			mu.Lock()
			defer mu.Unlock()
			steered = append(steered, target.TurnID)
			steer <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(steer)
			return nil
		},
	}
	f, _, runner, turn := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	close(turn.resume)
	require.NoError(t, f.store.Access.Set(t.Context(), "play", "play-location", uWriter, grant("plays:read"), nil))
	starter := identity.WithActor(context.Background(), identity.Actor{ID: uOwner, Session: true})
	teammate := identity.WithActor(context.Background(), identity.Actor{ID: uWriter, Session: true})

	trail, err := runner.Run(starter, plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaWeb})
	require.NoError(t, err)
	<-turn.ready
	require.Eventually(t, func() bool {
		got, err := runner.GetTrail(starter, trail.ID)
		return err == nil && got.State == plays.TrailRunning
	}, 10*time.Second, 10*time.Millisecond)
	_, err = f.svc.chatSvc.PostMessage(as(uOwner), trail.ConversationID, uOwner, "the deploy key is in the vault")

	require.NoError(t, err)
	_, err = runner.Steer(teammate, trail.ID, "The flag is called BETA_X", plays.ViaWeb)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "not until the starter lets teammates steer")
	_, err = runner.SetTeammatesSteer(starter, trail.ID, true, plays.ViaWeb)
	require.NoError(t, err)
	_, err = runner.Steer(teammate, trail.ID, "The flag is called BETA_X", plays.ViaWeb)
	require.NoError(t, err)
	<-turn.ready
	<-turn.done

	mu.Lock()
	assert.Equal(t, []string{"msg-steer"}, steered, "promoted into the run, by its own turn")
	require.Len(t, prompts, 2)
	sent := prompts[1]
	mu.Unlock()
	first, rest, _ := strings.Cut(sent, "\n")
	assert.Regexp(t, `^New message from `+uWriter+` at \d{4}-\d{2}-\d{2} \d{2}:\d{2}:$`, first, "the steer is headed by its author, never the starter")
	assert.Contains(t, rest, "is a teammate who did not start this run, steering it while it runs")
	assert.Contains(t, sent, "----- BEGIN STEERING MESSAGE ")
	assert.NotContains(t, sent, "deploy key", "no thread history goes with a steer")
	messages, err := f.svc.chatSvc.ListMessages(as(uOwner), trail.ConversationID, uOwner, 50)
	require.NoError(t, err)
	var posted bool
	for _, m := range messages {
		posted = posted || (m.AuthorID == uWriter && m.Body == "The flag is called BETA_X" && len(m.Mentions) == 0)
	}
	assert.True(t, posted, "the thread shows the steer as its author's")
	got, err := runner.GetTrail(starter, trail.ID)
	require.NoError(t, err)
	assert.Equal(t, plays.TrailRunning, got.State, "the run keeps going")
	assert.True(t, strings.HasPrefix(got.Activity[len(got.Activity)-1].Tool, "@"), "the trail names who steered")

	run <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
	close(run)
	<-turn.done
}
