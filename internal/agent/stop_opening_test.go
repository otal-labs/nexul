package agent

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// openingTurn is a harness that takes a prompt on th-1 and says nothing until it is given up on, and starts the prompt's
// turn later.
type openingTurn struct {
	// unsent is a turn given up before its prompt left.
	unsent bool
	// answered is a harness that answers although the turn was given up in that moment.
	answered bool

	// begins is closed as the harness starts the prompt's turn.
	begins chan struct{}

	takenBack []harness.Target
	watched   int
	started   harness.Target
}

func (o *openingTurn) client() *harnesstest.Client {
	return &harnesstest.Client{
		StartTurnFn: func(ctx context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			if o.unsent {
				<-ctx.Done()
				return harness.StartResult{}, ctx.Err()
			}
			tgt.Opening("th-1")
			o.started = tgt
			<-ctx.Done()
			if o.answered {
				return harness.StartResult{SessionID: "th-1", TurnID: "msg-1", Updates: updatesChan()}, nil
			}
			return harness.StartResult{}, &harness.UnansweredError{Err: ctx.Err()}
		},
		TakeBackFn: func(_ context.Context, tgt harness.Target) (string, error) {
			<-o.begins
			o.takenBack = append(o.takenBack, tgt)
			return "run-1", nil
		},
		WatchFn: func(context.Context, harness.Target) (harness.StartResult, error) {
			o.watched++
			return harness.StartResult{SessionID: "th-1", Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnInterrupted}})}, nil
		},
	}
}

// A Stop finds the turn sent to the harness, which has not answered yet: the turn ends at once and its agent is stopped as
// soon as the harness starts it. With the app open the harness reports that agent as news, which must not follow it again.
func TestInterrupt_TurnStillOpening_EndsItOnceAndStopsItsAgent(t *testing.T) {
	for name, o := range map[string]*openingTurn{
		"the harness has not answered":       {},
		"the harness answers at that moment": {answered: true},
		"the prompt had not left yet":        {unsent: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o.begins = make(chan struct{})
				conv, obs := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1", SeenMarker: "run-0"}), &fakeObserver{}
				svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(o.client()), Live: &fakeLive{}})
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go", Observer: obs})
				}()
				synctest.Wait()

				require.NoError(t, svc.Interrupt(t.Context(), "conv-1"))
				<-ended
				synctest.Wait()

				assert.Equal(t, harness.TurnInterrupted, obs.result.State)
				assert.False(t, obs.started)
				if o.unsent {
					time.Sleep(time.Minute)
					synctest.Wait()
					assert.Empty(t, o.takenBack, "there is no agent to look for")
					assert.Empty(t, svc.following)
					return
				}
				svc.OnSessionUpdate("u-1", "c-1", harness.SessionUpdate{SessionID: "th-1", Working: true, Latest: "run-1"})
				close(o.begins)
				synctest.Wait()
				require.Len(t, o.takenBack, 1)
				assert.Equal(t, "th-1", o.takenBack[0].SessionID)
				assert.NotEmpty(t, o.started.TurnID)
				assert.Equal(t, o.started.TurnID, o.takenBack[0].TurnID, "only the prompt's own turn is stopped")
				assert.Equal(t, "run-1", conv.seen["conv-1"])

				conv.conv.SeenMarker = conv.seen["conv-1"]
				svc.OnSessionUpdate("u-1", "c-1", harness.SessionUpdate{SessionID: "th-1", Latest: "run-1"})
				synctest.Wait()
				assert.Zero(t, o.watched, "the agent being stopped is no news")
				_, notes := conv.snapshot()
				require.Len(t, notes, 1)
				assert.Equal(t, "Agent turn interrupted.", notes[0].body)
			})
		})
	}
}

// Every turn on the conversation is either given up or interrupted, whatever opens while the Stop runs.
func TestInterrupt_OneTurnOpenAndOneOpening_StopsBoth(t *testing.T) {
	opening, giveUp := context.WithCancelCause(t.Context())
	defer giveUp(nil)
	interrupted := 0
	client := &harnesstest.Client{InterruptFn: func(context.Context, harness.Target) error { interrupted++; return nil }}
	svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Live: &fakeLive{}})
	svc.active["conv-1"] = []*activeTurn{{client: client}, {client: client, abort: giveUp}}

	require.NoError(t, svc.Interrupt(t.Context(), "conv-1"))
	require.ErrorIs(t, context.Cause(opening), errStoppedOpening)
	assert.Equal(t, 1, interrupted)
}

func TestRunTurn_GivenUpAsTheServerStops_LeavesTheAgentToTheNextBoot(t *testing.T) {
	stopping, taken := make(chan struct{}), 0
	client := &harnesstest.Client{
		StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			tgt.Opening("th-1")
			close(stopping)
			return harness.StartResult{}, &harness.UnansweredError{Err: context.Canceled}
		},
		TakeBackFn: func(context.Context, harness.Target) (string, error) { taken++; return "", nil },
	}
	svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Targets: &fakeTargets{target: testTarget()},
		Harnesses: harnesstest.Registry(client), Live: &fakeLive{}, Shutdown: stopping})
	synctest.Test(t, func(t *testing.T) {
		svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go"})
		synctest.Wait()
	})
	assert.Zero(t, taken)
}

func TestTakeBack_AfterARestart_WaitsForTheComputerThenStopsTheTurnItNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &openingTurn{begins: make(chan struct{})}
		close(o.begins)
		targets := &fakeTargets{target: testTarget()}
		targets.offlineFor.Store(5)
		conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1", SeenMarker: "run-0"})
		svc := NewService(Config{Conversations: conv, Targets: targets, Harnesses: harnesstest.Registry(o.client()), Live: &fakeLive{}})

		svc.TakeBack(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", TurnID: "tr-1", Target: &TargetOverride{ThreadID: "th-1", ComputerID: "c-1"}})
		svc.OnSessionUpdate("u-1", "c-1", harness.SessionUpdate{SessionID: "th-1", Working: true, Latest: "run-1"})
		time.Sleep(10 * time.Second)
		synctest.Wait()

		assert.EqualValues(t, 6, targets.resolves.Load(), "it was offline for five looks")
		require.Len(t, o.takenBack, 1)
		assert.Equal(t, []string{"th-1", "tr-1"}, []string{o.takenBack[0].SessionID, o.takenBack[0].TurnID})
		assert.Equal(t, "run-1", conv.seen["conv-1"])
		assert.Zero(t, o.watched)
		assert.Empty(t, svc.following, "news on the thread is followed again")
	})
}

// stopOpening runs a turn on th-1 that a Stop gives up while it opens; takeBack is what the harness then says.
func stopOpening(t *testing.T, conv *fakeConversations, takeBack func() (string, error), watched *[]harness.Target) *Service {
	t.Helper()
	client := &harnesstest.Client{
		StartTurnFn: func(ctx context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			tgt.Opening("th-1")
			<-ctx.Done()
			return harness.StartResult{}, &harness.UnansweredError{Err: ctx.Err()}
		},
		TakeBackFn: func(context.Context, harness.Target) (string, error) { return takeBack() },
		WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
			*watched = append(*watched, tgt)
			return harness.StartResult{SessionID: "th-1", Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}})}, nil
		},
	}
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: reporting(client), Live: &fakeLive{}})
	go svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go"})
	synctest.Wait()
	require.NoError(t, svc.Interrupt(t.Context(), "conv-1"))
	synctest.Wait()
	return svc
}

// Someone types on the thread in the harness while Nexul looks for the prompt there: their work shows once the look ends.
func TestTakeBack_NewsMeanwhile_IsFollowedWhenTheLookEnds(t *testing.T) {
	for name, tt := range map[string]struct {
		seen, thread, since string
		result              func() (string, error)
	}{
		"the prompt never came":                {"run-0", "th-1", "run-0", func() (string, error) { return "", harness.ErrSessionGone }},
		"the turn was stopped":                 {"run-0", "th-1", "run-1", func() (string, error) { return "run-1", nil }},
		"on a thread the stopped turn opened":  {"", "", sinceStart, func() (string, error) { return "", harness.ErrSessionGone }},
		"the harness could not be reached yet": {"run-0", "th-1", "run-0", func() (string, error) { return "", errors.New("no route") }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := make(chan struct{})
				var watched []harness.Target
				conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: tt.thread, SeenMarker: tt.seen})
				svc := stopOpening(t, conv, func() (string, error) { <-over; return tt.result() }, &watched)

				svc.OnSessionUpdate("u-1", "c-1", harness.SessionUpdate{SessionID: "th-1", Working: true, Latest: "run-typed"})
				synctest.Wait()
				assert.Empty(t, watched, "the look has the thread")
				close(over)
				synctest.Wait()
				require.Len(t, watched, 1)
				assert.Equal(t, tt.since, watched[0].Since)
				assert.Empty(t, svc.held)
			})
		})
	}
}

func TestTakeBack_HarnessOutOfReach_SaysTheAgentMayStillWork(t *testing.T) {
	for name, tt := range map[string]struct {
		err  error
		want []string
	}{
		"out of reach":          {errors.New("no route"), []string{"Agent turn interrupted.", stillWorkingLine}},
		"the prompt never came": {harness.ErrSessionGone, []string{"Agent turn interrupted."}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1", SeenMarker: "run-0"})
				stopOpening(t, conv, func() (string, error) { return "", tt.err }, new([]harness.Target))
				_, notes := conv.snapshot()
				var said []string
				for _, n := range notes {
					said = append(said, n.body)
				}
				assert.ElementsMatch(t, tt.want, said)
			})
		})
	}
}

// A boot looks for a prompt whose worktree is still being made; a Stop then ends the run and its agent once that starts.
func TestInterrupt_WhileABootLooksForTheTurn_TakesItBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var takenBack []harness.Target
		client := &harnesstest.Client{
			WatchFn: func(ctx context.Context, _ harness.Target) (harness.StartResult, error) {
				<-ctx.Done()
				return harness.StartResult{}, ctx.Err()
			},
			TakeBackFn: func(_ context.Context, tgt harness.Target) (string, error) {
				takenBack = append(takenBack, tgt)
				return "run-1", nil
			},
		}
		conv, obs := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"}), &fakeObserver{}
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		go svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", Watch: true, TurnID: "tr-1", OnlyTurn: true, Observer: obs})
		synctest.Wait()
		require.NoError(t, svc.Interrupt(t.Context(), "conv-1"))
		synctest.Wait()

		assert.Equal(t, harness.TurnInterrupted, obs.result.State)
		require.Len(t, takenBack, 1)
		assert.Equal(t, []string{"th-1", "tr-1"}, []string{takenBack[0].SessionID, takenBack[0].TurnID})
	})
}

// Protocol 1 names no turn once it runs, and aborts whatever is active: a Stop tried again has to say which turn it was for.
func TestInterrupt_TriedAgain_NamesTheTurnItMissedAndNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var stops []harness.Target
		client := &harnesstest.Client{
			StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
				updates := make(chan harness.Update)
				go func() { <-release; close(updates) }()
				return harness.StartResult{SessionID: "th-1", Updates: updates, PromptSent: true}, nil
			},
			InterruptFn: func(_ context.Context, target harness.Target) error {
				stops = append(stops, target)
				if len(stops) == 1 {
					return apperrs.Retryable(errors.New("no route to the computer"))
				}
				return nil
			},
		}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"}), Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		for _, id := range []string{"tr-1", "tr-2"} {
			go svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go", TurnID: id})
			synctest.Wait()
		}
		require.NoError(t, svc.Interrupt(t.Context(), "conv-1"))
		time.Sleep(stopAgainWithin)
		synctest.Wait()
		require.Len(t, stops, 3)
		assert.Equal(t, []any{"tr-2", true}, []any{stops[2].TurnID, stops[2].OnlyTurn}, "the newest turn was asked first, and missed")
		close(release)
		synctest.Wait()
	})
}
