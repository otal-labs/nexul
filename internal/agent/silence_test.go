package agent

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

const noSignalReply = "Agent turn failed: turn gave no completion signal"

// chatTurn fires an @Agent mention whose harness turn reads the returned channel.
func chatTurn(t *testing.T) (*Service, *fakeConversations, chan harness.Update) {
	t.Helper()
	ch := make(chan harness.Update, 16)
	conv := newFakeConversations(Conversation{ID: "conv-1"})
	client := &fakeHarness{startResult: harness.StartResult{SessionID: "sess-1", Updates: ch}}
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: registryOf(client), Live: &fakeLive{}})
	require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent go", true)))
	synctest.Wait()
	return svc, conv, ch
}

func TestHandleMessageCreated_UpdatesKeepArriving_TurnRunsPastTenMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, conv, ch := chatTurn(t)
		for range 8 {
			time.Sleep(5 * time.Minute)
			ch <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Tool: "Bash", Summary: "go test"}}
		}
		ch <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-1", Text: "All green.", Streaming: false}}
		ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(ch)
		synctest.Wait()

		replies, systemPosts := conv.snapshot()
		assert.Empty(t, systemPosts, "forty minutes of steady updates is a working turn, not a lost one")
		require.Len(t, replies, 1)
		assert.Equal(t, "All green.", replies[0].body)
	})
}

func TestHandleMessageCreated_FifteenMinutesOfSilence_PostsTheNoSignalMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, conv, _ := chatTurn(t)

		time.Sleep(15*time.Minute - time.Second)
		synctest.Wait()
		_, systemPosts := conv.snapshot()
		require.Empty(t, systemPosts, "the window has not elapsed yet")

		time.Sleep(time.Second)
		synctest.Wait()
		_, systemPosts = conv.snapshot()
		require.Len(t, systemPosts, 1)
		assert.Contains(t, systemPosts[0].body, noSignalReply)
	})
}

func TestHandleMessageCreated_HarnessNeverAnswersDuringSetup_FailsAtFifteenMinutes(t *testing.T) {
	startHangs := func(ctx context.Context, _ harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		<-ctx.Done()
		return harness.StartResult{}, ctx.Err()
	}
	tests := []struct {
		name    string
		targets *fakeTargets
		client  *harnesstest.Client
		want    string
	}{
		{"target check", &fakeTargets{hang: true}, &harnesstest.Client{}, "@Agent couldn't start: the harness did not answer within 15m0s"},
		{"version probe", &fakeTargets{target: testTarget()}, &harnesstest.Client{
			VersionFn:   func(ctx context.Context, _ string) (string, error) { <-ctx.Done(); return "", ctx.Err() },
			StartTurnFn: startHangs,
		}, "Agent turn failed to start: the harness did not answer within 15m0s"},
		{"turn start", &fakeTargets{target: testTarget()}, &harnesstest.Client{StartTurnFn: startHangs},
			"Agent turn failed to start: the harness did not answer within 15m0s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conv := newFakeConversations(Conversation{ID: "conv-1"})
				svc := NewService(Config{Conversations: conv, Targets: tt.targets, Harnesses: harnesstest.Registry(tt.client), Live: &fakeLive{}})
				require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent go", true)))

				time.Sleep(15*time.Minute - time.Second)
				synctest.Wait()
				_, systemPosts := conv.snapshot()
				require.Empty(t, systemPosts, "setup gets the whole window")

				time.Sleep(time.Second)
				synctest.Wait()
				_, systemPosts = conv.snapshot()
				require.Len(t, systemPosts, 1, "a harness that never answers fails the turn instead of hanging it")
				assert.Contains(t, systemPosts[0].body, tt.want)
			})
		})
	}
}

func TestHandleMessageCreated_PendingQuestion_PausesTheWindowUntilAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, conv, ch := chatTurn(t)
		q := question()
		ch <- harness.Update{Question: &q}
		time.Sleep(time.Minute)
		ch <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityNote, CallID: "handoff:run-1", Summary: "Waiting for work handed off in T3 Code"}}

		time.Sleep(45 * time.Minute)
		synctest.Wait()
		replies, systemPosts := conv.snapshot()
		require.Empty(t, systemPosts, "the user's silence is not the harness's, and an update under the question does not restart the window")
		require.Len(t, replies, 1, "only the question card")

		answer := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Selected: []string{"Yes"}}}}
		require.NoError(t, svc.Answer(t.Context(), "conv-1", "req-1", answer))
		time.Sleep(15*time.Minute - time.Second)
		synctest.Wait()
		_, systemPosts = conv.snapshot()
		require.Empty(t, systemPosts, "the answer starts a whole new window")

		time.Sleep(time.Second)
		synctest.Wait()
		_, systemPosts = conv.snapshot()
		require.Len(t, systemPosts, 1, "once answered, a harness that goes quiet is caught again")
		assert.Contains(t, systemPosts[0].body, noSignalReply)
	})
}

func TestAnswer_TwoTurnsPausedOnTheirOwnQuestions_WakesOnlyTheTurnThatAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := make(chan harness.Update, 4), make(chan harness.Update, 4)
		h := &followUpHarness{sessionIDs: []string{"thread-1", "thread-2"}, updates: []<-chan harness.Update{first, second}}
		var answeredOn []string
		client := h.client()
		client.AnswerFn = func(_ context.Context, target harness.Target, _ string, _ harness.QuestionAnswer) error {
			answeredOn = append(answeredOn, target.SessionID)
			return nil
		}
		conv := newFakeConversations(Conversation{ID: "conv-1"})
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		for _, body := range []string{"@Agent first", "@Agent second"} {
			require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", body, true)))
			synctest.Wait()
		}
		asked, waiting := question(), question()
		waiting.RequestID = "req-2"
		first <- harness.Update{Question: &asked}
		second <- harness.Update{Question: &waiting}
		time.Sleep(time.Hour)
		synctest.Wait()

		answer := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Selected: []string{"Yes"}}}}
		require.NoError(t, svc.Answer(t.Context(), "conv-1", "req-1", answer))
		assert.Equal(t, []string{"thread-1"}, answeredOn, "the answer goes to the turn that asked, though a newer one runs")
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		_, systemPosts := conv.snapshot()
		require.Len(t, systemPosts, 1, "the answered turn's window runs again; the other stays paused on its own question")
		assert.Contains(t, systemPosts[0].body, noSignalReply)

		second <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(second)
		synctest.Wait()
	})
}

func TestAnswerSecret_PendingSecret_ShowsTheCardAndHandsTheValueOnlyToTheHarness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan harness.Update, 16)
		conv := newFakeConversations(Conversation{ID: "conv-1"})
		var sent []string
		client := &fakeHarness{startResult: harness.StartResult{SessionID: "sess-1", Updates: ch}}
		client.AnswerSecretFn = func(_ context.Context, target harness.Target, requestID, secret string) error {
			sent = append(sent, target.SessionID+" "+requestID+" "+secret)
			return nil
		}
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: registryOf(client), Live: &fakeLive{}})
		require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent go", true)))
		synctest.Wait()

		ch <- harness.Update{Secret: &harness.SecretRequest{ID: "ti-1", Label: "Acme API key", Reason: "The check calls Acme."}}
		time.Sleep(45 * time.Minute)
		synctest.Wait()
		replies, systemPosts := conv.snapshot()
		require.Empty(t, systemPosts, "the user's silence is not the harness's")
		require.Len(t, replies, 1)
		assert.Equal(t, "```nexul-secret\n{\"id\":\"ti-1\",\"label\":\"Acme API key\",\"reason\":\"The check calls Acme.\"}\n```", replies[0].body)

		require.NoError(t, svc.AnswerSecret(t.Context(), "conv-1", "u-2", "ti-1", "acme_test_1"))
		assert.Equal(t, []string{"sess-1 ti-1 acme_test_1"}, sent)
		conv.mu.Lock()
		assert.Equal(t, []fakePost{{conversationID: "conv-1", viaUserID: "u-2", body: "Answered: saved the secret"}}, conv.userPosts,
			"the thread records the answer, never the value")
		conv.mu.Unlock()

		time.Sleep(15 * time.Minute)
		synctest.Wait()
		_, systemPosts = conv.snapshot()
		require.Len(t, systemPosts, 1, "once answered, a harness that goes quiet is caught again")
	})
}

// A thread may hold two people's turns, each on a computer of their own: a value goes to the one that asked, or nowhere.
func TestAnswerSecret_AnotherPersonsComputerNeverHearsTheValue(t *testing.T) {
	for name, tt := range map[string]struct {
		asked, ended bool
		want         error
	}{
		"the one that asked is out of reach":          {asked: true, want: apperrs.ErrRetryable},
		"the one that asked has ended":                {asked: true, ended: true, want: apperrs.ErrConflict},
		"none is known to have asked since a restart": {want: apperrs.ErrConflict},
		"only the other is back since a restart":      {ended: true, want: apperrs.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			var heard []string
			client := &harnesstest.Client{AnswerSecretFn: func(_ context.Context, target harness.Target, _, _ string) error {
				heard = append(heard, target.SessionID)
				return fmt.Errorf("%w: laptop-1 is not connected", apperrs.ErrRetryable)
			}}
			svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Live: &fakeLive{}})
			asker := &activeTurn{client: client, target: harness.Target{SessionID: "thread-1"}, computerID: "c-1", viaUserID: "u-1"}
			svc.setActive("conv-1", asker)
			svc.setActive("conv-1", &activeTurn{client: client, target: harness.Target{SessionID: "thread-2"}, computerID: "c-2", viaUserID: "u-2"})
			if tt.asked {
				svc.ask(asker, "ti-1")
			}
			if tt.ended {
				svc.clearActive("conv-1", asker)
			}

			err := svc.AnswerSecret(t.Context(), "conv-1", "u-1", "ti-1", "acme_test_1")

			require.ErrorIs(t, err, tt.want)
			assert.NotContains(t, heard, "thread-2")
		})
	}
}

// With no turn known to have asked and several computers at work, an answer is tried on none of them, and is posted
// nowhere as given.
func TestAnswer_NoneKnownToHaveAskedOnSeveralComputers_IsHeldBack(t *testing.T) {
	var heard []string
	client := &harnesstest.Client{AnswerFn: func(_ context.Context, target harness.Target, _ string, _ harness.QuestionAnswer) error {
		heard = append(heard, target.SessionID)
		return nil
	}}
	conv := newFakeConversations(Conversation{ID: "conv-1"})
	svc := NewService(Config{Conversations: conv, Live: &fakeLive{}})
	for _, n := range []string{"1", "2"} {
		svc.setActive("conv-1", &activeTurn{client: client, target: harness.Target{SessionID: "thread-" + n}, computerID: "c-" + n, viaUserID: "u-1"})
	}
	_, err := conv.PostAgentReply(t.Context(), "conv-1", "u-1", QuestionMessageBody(harness.Question{RequestID: "req-1"}), nil)
	require.NoError(t, err)
	answer := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Selected: []string{"Yes"}}}}

	require.ErrorIs(t, svc.Answer(t.Context(), "conv-1", "req-1", answer), apperrs.ErrRetryable, "a run's trail")
	require.ErrorIs(t, svc.AnswerFromChat(identitytest.OwnDevice(onDevice(t, "u-1")), "conv-1", "u-1", "req-1", answer), apperrs.ErrRetryable)
	assert.Empty(t, heard)
	assert.Empty(t, conv.userPosts)
}

func TestAnswerSecret_Refusals(t *testing.T) {
	svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Live: &fakeLive{}})
	require.ErrorIs(t, svc.AnswerSecret(t.Context(), "conv-1", "u-1", " ", "x"), apperrs.ErrInvalid)
	require.ErrorIs(t, svc.AnswerSecret(t.Context(), "conv-1", "u-1", "ti-1", "x"), apperrs.ErrNotFound, "no turn is waiting")
}
