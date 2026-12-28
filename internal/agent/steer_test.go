package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// steerHarness opens turn-1, turn-2, ... on one thread, each fed by its own channel, and records steers and stops.
type steerHarness struct {
	mu          sync.Mutex
	updates     []chan harness.Update
	opened      int
	providers   []string
	prompts     []harness.TurnPrompts
	steered     []string
	interrupted []string
	answered    []string
	steerErr    error
}

func (h *steerHarness) client() *harnesstest.Client {
	return &harnesstest.Client{
		KindValue: harness.KindT3CodeV2,
		StartTurnFn: func(_ context.Context, t harness.Target, _ string, p harness.TurnPrompts) (harness.StartResult, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.opened++
			h.providers = append(h.providers, t.Provider)
			h.prompts = append(h.prompts, p)
			return harness.StartResult{SessionID: "thread-1", TurnID: fmt.Sprintf("turn-%d", h.opened), Updates: h.updates[h.opened-1], PromptSent: true}, nil
		},
		SteerFn: func(_ context.Context, t harness.Target) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.steered = append(h.steered, t.TurnID)
			return h.steerErr
		},
		InterruptFn: func(_ context.Context, t harness.Target) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			// A stop that may fall back to whatever runs is recorded as such: a steer's never may.
			if !t.OnlyTurn {
				h.interrupted = append(h.interrupted, "any:"+t.TurnID)
				return nil
			}
			h.interrupted = append(h.interrupted, t.TurnID)
			return nil
		},
		AnswerFn: func(_ context.Context, t harness.Target, _ string, _ harness.QuestionAnswer) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.answered = append(h.answered, t.TurnID)
			return nil
		},
	}
}

func closedChan() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

func ownComputer() *pairing.ResolvedTarget {
	return &pairing.ResolvedTarget{Computer: pairing.Computer{ID: "c-1", UserID: "u-1", Kind: harness.KindT3CodeV2, Name: "laptop"}, HarnessProjectID: "proj-1"}
}

// runUnderWay starts the run's own turn and waits until it is going; close its channel to end it.
func runUnderWay(t *testing.T, svc *Service, run chan harness.Update, heldTo []string) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunTurn(eventbus.WithHeldTo(t.Context(), heldTo), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1"})
	}()
	run <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Summary: "Read main.go"}}
	return done
}

// TestSteer_ASteerTheRunDoesNotTakeIsStoppedNeverRunOnItsOwn: a steer is promoted into the run under way or stopped by
// its own turn id; a switch turned off, a refused promotion or a message that started a run of its own never reaches the
// harness as a turn of the starter's, and the run itself is never the one stopped.
func TestSteer_ASteerTheRunDoesNotTakeIsStoppedNeverRunOnItsOwn(t *testing.T) {
	tests := []struct {
		name          string
		allow         bool
		steerErr      error
		updates       []harness.Update
		wantSteered   []string
		wantStopped   []string
		wantDelivered bool
	}{
		{"delivered", true, nil, []harness.Update{{Queued: new(true)}, {Terminal: &harness.TurnResult{State: harness.TurnDone}}}, []string{"turn-2"}, nil, true},
		{"the harness said nothing for two minutes", true, nil, nil, nil, []string{"turn-2"}, false},
		{"teammate steering turned off before it was taken in", false, nil, []harness.Update{{Queued: new(true)}}, nil, []string{"turn-2"}, false},
		{"the harness refused to promote it", true, fmt.Errorf("%w: nothing is running", apperrs.ErrConflict), []harness.Update{{Queued: new(true)}}, []string{"turn-2"}, []string{"turn-2"}, false},
		{"it started a run of its own", true, nil, []harness.Update{{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Summary: "Run rm -rf"}}}, nil, []string{"turn-2"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run, steer := make(chan harness.Update), make(chan harness.Update, len(tt.updates)+1)
				h := &steerHarness{updates: []chan harness.Update{run, steer}, steerErr: tt.steerErr}
				conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"})
				images := newFakeAttachmentReader()
				images.items["img-1"] = StoredAttachment{Name: "shot.png", MIME: "image/png", Bytes: []byte("bytes")}
				svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: ownComputer()}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{},
					Attachments: images})
				runDone := runUnderWay(t, svc, run, nil)
				for _, u := range tt.updates {
					steer <- u
				}
				obs := &fakeObserver{}
				steerDone := make(chan struct{})
				go func() {
					defer close(steerDone)
					svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", From: "u-2", RequestBody: "use BETA_X ![shot](/api/attachments/img-1)",
						KeepThread: true, Silence: 2 * time.Minute, Play: &PlayContext{}, Observer: obs, SteerOnly: func() bool { return tt.allow }})
				}()
				synctest.Wait()
				if tt.updates == nil {
					<-steerDone
				}
				if !tt.wantDelivered && tt.updates != nil {
					steer <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnInterrupted}}
				}
				close(steer)
				<-steerDone

				require.Len(t, h.prompts, 2)
				assert.True(t, strings.HasPrefix(h.prompts[1].Incremental, "New message from u-2 at "), "the teammate is the steer's author, not the starter: %q", h.prompts[1].Incremental)
				assert.Zero(t, images.calls["img-1"], "a teammate's linked image is never read under the starter's access")
				assert.Equal(t, tt.wantSteered, h.steered)
				assert.Equal(t, tt.wantStopped, h.interrupted, "only the steer's own message is stopped")
				require.NotNil(t, obs.result)
				assert.Equal(t, tt.wantDelivered, obs.result.State == harness.TurnDone)
				replies, notices := conv.snapshot()
				assert.Empty(t, replies, "a steer posts no reply of its own")
				assert.Empty(t, notices, "nor a notice; the run's trail says what became of it")
				close(run)
				<-runDone
			})
		})
	}
}

// TestSteer_NeverOpensWhereItCouldNotBeHeld: a steer is refused before anything reaches the harness on someone else's
// computer (its owner never consented), on the older orchestrator (which can't promote it or stop just it), beside no
// run under way, or beside a run opened under another held-to list (ADR 0249).
func TestSteer_NeverOpensWhereItCouldNotBeHeld(t *testing.T) {
	tests := []struct {
		name     string
		computer func(*pairing.ResolvedTarget)
		run      bool
		runHeld  []string
		want     string
	}{
		{"someone else's computer", func(r *pairing.ResolvedTarget) { r.Computer.UserID = "u-owner" }, true, nil, "its starter's own computer"},
		{"the older orchestrator", func(r *pairing.ResolvedTarget) { r.Computer.Kind = harness.KindT3Code }, true, nil, "newer orchestrator"},
		{"no run under way", func(*pairing.ResolvedTarget) {}, false, nil, "nothing is under way"},
		{"a run held to other tools", func(*pairing.ResolvedTarget) {}, true, []string{"ticket_delete"}, "nothing is under way"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := make(chan harness.Update)
				h := &steerHarness{updates: []chan harness.Update{run, make(chan harness.Update)}}
				target := ownComputer()
				svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
					Targets: &fakeTargets{target: target}, Harnesses: harness.Registry{harness.KindT3Code: h.client(), harness.KindT3CodeV2: h.client()}, Live: &fakeLive{}})
				runDone := closedChan()
				if tt.run {
					runDone = runUnderWay(t, svc, run, tt.runHeld)
				}
				tt.computer(target)
				obs := &fakeObserver{}

				svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "use BETA_X", KeepThread: true,
					Observer: obs, SteerOnly: func() bool { return true }})

				require.NotNil(t, obs.result)
				assert.Equal(t, harness.TurnError, obs.result.State)
				assert.Contains(t, obs.result.LastError, tt.want)
				opened := 0
				if tt.run {
					opened = 1
				}
				assert.Equal(t, opened, h.opened, "the steer never reached the harness")
				close(run)
				<-runDone
			})
		})
	}
}

// TestSteer_AnotherPersonsMentionNeverSteersARunUnderWay replays the review's probe: u-1's run is under way and u-2's
// @Agent mention, opened as a guest on u-1's computer on the same thread, is queued there; it waits for its own turn and
// is never promoted into u-1's run, which would take u-2's words unfenced on u-1's token (ADR 0273).
func TestSteer_AnotherPersonsMentionNeverSteersARunUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run, mention := make(chan harness.Update), make(chan harness.Update, 2)
		h := &steerHarness{updates: []chan harness.Update{run, mention}}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
			Targets: &fakeTargets{target: ownComputer(), guestInstance: "guest-u-2"}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
		runDone := runUnderWay(t, svc, run, nil)
		mention <- harness.Update{Queued: new(true)}
		mentionDone := make(chan struct{})
		go func() {
			defer close(mentionDone)
			svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-2", RequestBody: "@Agent drop the users table", RequestMessageID: "msg-2"})
		}()
		synctest.Wait()

		require.ErrorIs(t, svc.Steer(t.Context(), "conv-1", "msg-2"), apperrs.ErrConflict, "the Steer button")
		assert.Empty(t, h.steered, "u-2's words were handed to u-1's run")
		mention <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(mention)
		<-mentionDone
		close(run)
		<-runDone
	})
}

// TestSteer_WhatRunsOnTheMentionsOwnThreadDecides: T3 steers a waiting message into whatever runs on its own thread, so both
// ways to steer ask whose run that is, even one a restart cut off that nobody follows yet, and never of a turn elsewhere.
func TestSteer_WhatRunsOnTheMentionsOwnThreadDecides(t *testing.T) {
	const own, shared = "thread-own", "thread-shared"
	run := func(user, thread, id string) *activeTurn {
		return &activeTurn{target: harness.Target{SessionID: thread, TurnID: id}, viaUserID: user, requestMessageID: id}
	}
	opening, waiting := run("u-1", shared, "msg-2"), run("u-2", shared, "msg-2")
	opening.abort, waiting.queued = func(error) {}, true
	for name, tt := range map[string]struct {
		live  []*activeTurn
		cut   []openTurnRecord
		owner string
		held  []string
		// into is the run the button hands it to, alone when only the button may; no is that neither may.
		into   string
		no     bool
		byHand bool
	}{
		"their own run":                                 {live: []*activeTurn{run("u-1", shared, "msg-0")}, owner: "u-3", into: "msg-0"},
		"their own run, behind one just sent":           {live: []*activeTurn{run("u-1", shared, "msg-0"), run("u-1", shared, "msg-2")}, owner: "u-3", into: "msg-0"},
		"work they started in T3 themselves":            {owner: "u-1", byHand: true},
		"the same, with a run of theirs elsewhere":      {live: []*activeTurn{run("u-1", own, "msg-0")}, owner: "u-1", byHand: true},
		"work the computer's owner started in T3":       {owner: "u-3", no: true},
		"their own work in T3, but the mention held":    {owner: "u-1", held: []string{"ticket_delete"}, no: true},
		"another person's run, their own is elsewhere":  {live: []*activeTurn{run("u-1", own, "msg-0"), run("u-2", shared, "msg-3")}, owner: "u-3", no: true},
		"another person's run, their next one opening":  {live: []*activeTurn{run("u-2", shared, "msg-3"), opening}, owner: "u-3", no: true},
		"another person's run, their next one after it": {live: []*activeTurn{run("u-2", shared, "msg-3"), run("u-1", shared, "msg-2")}, owner: "u-3", no: true},
		"the owner's work, their next one opening":      {live: []*activeTurn{opening}, owner: "u-3", no: true},
		"another person's run a restart cut off":        {cut: []openTurnRecord{{ID: "msg-2", UserID: "u-2", ThreadID: shared}}, owner: "u-1", no: true},
		"another person's answer a restart cut off":     {cut: []openTurnRecord{{ID: "msg-2", UserID: "u-2", Answer: true}}, owner: "u-1", no: true},
		"another person's cut-off run elsewhere":        {cut: []openTurnRecord{{ID: "msg-2", UserID: "u-2", ThreadID: own}}, owner: "u-1", byHand: true},
		"another person's message only waits too":       {live: []*activeTurn{waiting}, cut: []openTurnRecord{{ID: "msg-2", UserID: "u-2", ThreadID: shared}}, owner: "u-1", byHand: true},
	} {
		t.Run(name, func(t *testing.T) {
			var into []string
			client := &harnesstest.Client{SteerFn: func(_ context.Context, target harness.Target) error {
				into = append(into, target.TurnID+" into "+target.Into)
				return nil
			}}
			svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Live: &fakeLive{}})
			for _, r := range tt.cut {
				svc.noteOpen(t.Context(), Conversation{ID: "conv-1"}, r)
			}
			for _, a := range tt.live {
				svc.setActive("conv-1", a)
			}
			mention := run("u-1", shared, "msg-1")
			mention.client, mention.ownerID, mention.heldTo, mention.queued = client, tt.owner, tt.held, true
			svc.setActive("conv-1", mention)

			assert.Equal(t, !tt.no && !tt.byHand, svc.steerQueued(t.Context(), "conv-1", mention, mention.target), "by itself")
			err := svc.Steer(t.Context(), "conv-1", "msg-1")
			if tt.no {
				require.ErrorIs(t, err, apperrs.ErrConflict)
				assert.Empty(t, into)
				return
			}
			require.NoError(t, err)
			for _, got := range into {
				assert.Equal(t, "msg-1 into "+tt.into, got)
			}
		})
	}
}

// TestSteer_AHeldMentionIsNotHandedToARunHeldToLess: the button keeps to what a mention steered by itself does (ADR 0236).
func TestSteer_AHeldMentionIsNotHandedToARunHeldToLess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run, mention := make(chan harness.Update), make(chan harness.Update, 2)
		h := &steerHarness{updates: []chan harness.Update{run, mention}}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
			Targets: &fakeTargets{target: ownComputer()}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
		runDone := runUnderWay(t, svc, run, nil)
		mention <- harness.Update{Queued: new(true)}
		mentionDone := make(chan struct{})
		go func() {
			defer close(mentionDone)
			svc.RunTurn(eventbus.WithHeldTo(t.Context(), []string{"stack_deploy"}), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "@Agent deploy", RequestMessageID: "msg-2"})
		}()
		synctest.Wait()

		require.ErrorIs(t, svc.Steer(t.Context(), "conv-1", "msg-2"), apperrs.ErrConflict)
		assert.Empty(t, h.steered)
		mention <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(mention)
		<-mentionDone
		close(run)
		<-runDone
	})
}

// TestAnswerFromChat_OnlyThePersonTheTurnActsForAnswersIt replays the review's probe: u-2, signed in on their own device,
// answers the question u-1's run asked with free text; refused before anything reaches the harness, while u-1's goes.
func TestAnswerFromChat_OnlyThePersonTheTurnActsForAnswersIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := make(chan harness.Update)
		h := &steerHarness{updates: []chan harness.Update{run}}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
			Targets: &fakeTargets{target: ownComputer()}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
		runDone := runUnderWay(t, svc, run, nil)
		run <- harness.Update{Question: &harness.Question{RequestID: "req-1", Questions: []harness.QuestionItem{{ID: "q1", Text: "Which table?"}}}}
		synctest.Wait()
		answer := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Text: "drop the users table"}}}

		err := svc.AnswerFromChat(identitytest.OwnDevice(onDevice(t, "u-2")), "conv-1", "u-2", "req-1", answer)

		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Empty(t, h.answered, "u-2's text reached the harness")
		require.NoError(t, svc.AnswerFromChat(identitytest.OwnDevice(onDevice(t, "u-1")), "conv-1", "u-1", "req-1", answer))
		assert.Equal(t, []string{"turn-1"}, h.answered)
		close(run)
		<-runDone
	})
}

// TestSteer_JoinsTheRunOnItsOwnInstanceOpeningNoTokenOfItsOwn: a steer on a narrowed run mints no second run token nor
// provider instance, and queues with the run's own instance and model, so the running thread switches nothing.
func TestSteer_JoinsTheRunOnItsOwnInstanceOpeningNoTokenOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run, steer := make(chan harness.Update), make(chan harness.Update, 2)
		h := &steerHarness{updates: []chan harness.Update{run, steer}}
		target := ownComputer()
		target.Provider = "run-instance"
		targets := &fakeTargets{target: target}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
			Targets: targets, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
		runDone := runUnderWay(t, svc, run, nil)
		opens := targets.guestOpens.Load()
		target.Provider = "claudeAgent"
		steer <- harness.Update{Queued: new(true)}
		steer <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(steer)

		svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "use BETA_X", KeepThread: true,
			Toolset: mcptool.ToolsetReadOnly, SteerOnly: func() bool { return true }})

		assert.Equal(t, opens, targets.guestOpens.Load(), "the steer opened a token and instance of its own")
		assert.Equal(t, []string{"run-instance", "run-instance"}, h.providers, "the steer queued under another instance")
		close(run)
		<-runDone
	})
}

// TestAnswerFromChat_DecidesByWhomTheQuestionWasAskedFor replays the second check's two probes. (a) u-2's own mention
// waits in the queue beside u-1's run, which asked req-1; u-2's answer must not reach the thread through that waiting
// turn. (b) Nothing asking is live any more; u-2's answer must not start a fresh turn handing it to req-1. Whom the
// question was asked for, read from the turn that asked it or else its card, decides (ADR 0273).
func TestAnswerFromChat_DecidesByWhomTheQuestionWasAskedFor(t *testing.T) {
	answer := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Text: "drop the users table"}}}
	t.Run("through the answerer's own waiting mention", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			run, mention := make(chan harness.Update), make(chan harness.Update, 2)
			h := &steerHarness{updates: []chan harness.Update{run, mention}}
			svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
				Targets: &fakeTargets{target: ownComputer(), guestInstance: "guest-u-2"}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
			runDone := runUnderWay(t, svc, run, nil)
			run <- harness.Update{Question: &harness.Question{RequestID: "req-1", Questions: []harness.QuestionItem{{ID: "q1", Text: "Which table?"}}}}
			mention <- harness.Update{Queued: new(true)}
			mentionDone := make(chan struct{})
			go func() {
				defer close(mentionDone)
				svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-2", RequestBody: "@Agent hello", RequestMessageID: "msg-2"})
			}()
			synctest.Wait()

			require.ErrorIs(t, svc.AnswerFromChat(identitytest.OwnDevice(onDevice(t, "u-2")), "conv-1", "u-2", "req-1", answer), apperrs.ErrForbidden)
			assert.Empty(t, h.answered, "u-2's answer reached the thread through their waiting turn")

			mention <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(mention)
			<-mentionDone
			close(run)
			<-runDone
		})
	})
	t.Run("through a fresh turn once the asking turn is gone", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := &steerHarness{updates: []chan harness.Update{make(chan harness.Update)}}
			conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"})
			svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: ownComputer()}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
			_, err := conv.PostAgentReply(t.Context(), "conv-1", "u-1", QuestionMessageBody(harness.Question{RequestID: "req-1"}), nil)
			require.NoError(t, err)

			require.ErrorIs(t, svc.AnswerFromChat(identitytest.OwnDevice(onDevice(t, "u-2")), "conv-1", "u-2", "req-1", answer), apperrs.ErrForbidden)
			synctest.Wait()

			assert.Zero(t, h.opened, "u-2's answer started a turn handing it to u-1's question")
			replies, _ := conv.snapshot()
			conv.mu.Lock()
			assert.Empty(t, conv.userPosts)
			conv.mu.Unlock()
			assert.Len(t, replies, 1)
		})
	})
}

// TestRunTurn_AQueuedMentionThatTimesOutCancelsItsOwnMessage: u-2's mention, waiting behind u-1's long run, ends on
// silence; its message is cancelled in the harness's queue by its own turn id, never left there naming a guest
// instance and token already removed, and never stopping u-1's run.
func TestRunTurn_AQueuedMentionThatTimesOutCancelsItsOwnMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run, mention := make(chan harness.Update), make(chan harness.Update, 1)
		h := &steerHarness{updates: []chan harness.Update{run, mention}}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1", ThreadID: "thread-1"}),
			Targets: &fakeTargets{target: ownComputer(), guestInstance: "guest-u-2"}, Harnesses: harnesstest.Registry(h.client()), Live: &fakeLive{}})
		runDone := runUnderWay(t, svc, run, nil)
		mention <- harness.Update{Queued: new(true)}

		svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-2", RequestBody: "@Agent hello", RequestMessageID: "msg-2", Silence: 15 * time.Minute})

		assert.Equal(t, []string{"turn-2"}, h.interrupted, "only the waiting message is cancelled, by its own id")
		close(run)
		<-runDone
	})
}
