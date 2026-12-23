package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

var errProcessGone = errors.New("the process is gone")

// askProcess is one server process as an answering turn sees it: once dead it writes nothing more, as a killed one.
type askProcess struct {
	agentConversations
	dead atomic.Bool
}

func (p *askProcess) FailAsk(ctx context.Context, askID, reason string) error {
	if p.dead.Load() {
		return errProcessGone
	}
	return p.agentConversations.FailAsk(ctx, askID, reason)
}

func (p *askProcess) PostAskReply(ctx context.Context, conversationID, userID, askID, body string, handoffs []harness.Handoff) (string, error) {
	if p.dead.Load() {
		return "", errProcessGone
	}
	return p.agentConversations.PostAskReply(ctx, conversationID, userID, askID, body, handoffs)
}

func (p *askProcess) PostAgentReply(ctx context.Context, conversationID, userID, body string, handoffs []harness.Handoff) (string, error) {
	if p.dead.Load() {
		return "", errProcessGone
	}
	return p.agentConversations.PostAgentReply(ctx, conversationID, userID, body, handoffs)
}

func (p *askProcess) PostSystemMessage(ctx context.Context, conversationID, userID, body string) error {
	if p.dead.Load() {
		return errProcessGone
	}
	return p.agentConversations.PostSystemMessage(ctx, conversationID, userID, body)
}

// lostOnceDecided is a member's browser whose connection drops as soon as their decision is stored.
type lostOnceDecided struct {
	chat.Repo
	hangUp context.CancelFunc
}

func (r lostOnceDecided) DecideAsk(ctx context.Context, id, status string, at time.Time, evt func(*chat.Message) eventbus.OutboxEvent, request *chat.Message, requested ...eventbus.OutboxEvent) (*chat.Message, error) {
	defer r.hangUp()
	return r.Repo.DecideAsk(ctx, id, status, at, evt, request, requested...)
}

// lostOnceDecided is a member's browser whose connection drops as soon as their decision is stored.
// askComputers answers every turn with one computer, or with why there is none.
type askComputers struct{ offline bool }

func (c askComputers) ResolveTarget(context.Context, string, string) (*pairing.ResolvedTarget, error) {
	if c.offline {
		return nil, errors.New("the computer is offline")
	}
	return &pairing.ResolvedTarget{Computer: pairing.Computer{ID: "c-1", Kind: harness.KindT3Code}}, nil
}

func (c askComputers) ResolveConfirmedTarget(ctx context.Context, userID string, _ pairing.ResolvedTarget) (*pairing.ResolvedTarget, error) {
	return c.ResolveTarget(ctx, userID, "")
}

func (c askComputers) ResolveTargetOverride(ctx context.Context, userID, projectID, _, _, _ string, _ []harness.OptionSetting) (*pairing.ResolvedTarget, error) {
	return c.ResolveTarget(ctx, userID, projectID)
}

func (askComputers) HoldRun(context.Context, string, string, pairing.Computer, *harness.Target, bool) (*pairing.HeldRun, error) {
	return nil, nil
}

func (askComputers) ResumeHold(context.Context, pairing.Computer, string) (*pairing.HeldRun, error) {
	return nil, nil
}

func (askComputers) OpenGuestRun(context.Context, string, pairing.Computer, harness.Client, *harness.Target, mcptool.Toolset) (func(context.Context), error) {
	return func(context.Context) {}, nil
}

// askStory is what befalls one ask: the member's decision and how long it takes, what their computer and the answering
// turn then do ("" ends never), and what else happens before that turn is over.
type askStory struct {
	decision  string
	decided   time.Duration
	offline   bool
	turn      string
	turnTakes time.Duration
	meanwhile string
}

func drawAskStory(t *rapid.T) askStory {
	pick := func(label string, from ...string) string { return rapid.SampledFrom(from).Draw(t, label) }
	return askStory{
		decision:  pick("decision", "agree", "agree", "agree", "agree and lose the connection", "decline", "nothing", "withdraw"),
		decided:   time.Duration(rapid.SampledFrom([]int{0, 1, 5, 10, 14, 15}).Draw(t, "minutes to decide")) * time.Minute,
		offline:   rapid.IntRange(0, 7).Draw(t, "computer") == 7,
		turn:      pick("the turn ends", "reply", "reply", "reply", "reply", "error", "mute", "stopped", "refused", ""),
		turnTakes: time.Duration(rapid.IntRange(0, 20).Draw(t, "minutes the turn takes")) * time.Minute,
		meanwhile: pick("meanwhile", "nothing", "a restart before the turn", "a restart during the turn", "the asker withdraws it"),
	}
}

// askWorld is one wired server whose asks are told one story each, a day and a channel apart.
type askWorld struct {
	permFixture
	stories int
}

func newAskWorld(t *testing.T) *askWorld {
	w := &askWorld{permFixture: newPermFixture(t)}
	// database/sql's connection cleaner would start in one story's bubble and be stopped outside it.
	w.db.SetConnMaxLifetime(0)
	return w
}

// tell plays s out on virtual time and says what is wrong with how its ask ended, "" for nothing.
func (w *askWorld) tell(t *testing.T, s askStory) string {
	w.stories++
	wrong := ""
	synctest.Test(t, func(t *testing.T) {
		// Every bubble starts at the same instant, and two members may ask each other five times a day.
		time.Sleep(time.Duration(w.stories) * 25 * time.Hour)
		wrong = w.live(t, s)
	})
	return wrong
}

func (w *askWorld) live(t *testing.T, s askStory) string {
	chatSvc := w.svc.chatSvc
	client := &harnesstest.Client{StartTurnFn: func(ctx context.Context, _ harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		if s.turn == "refused" {
			return harness.StartResult{}, errors.New("the provider refused the turn")
		}
		updates := make(chan harness.Update, 2)
		go s.answer(ctx, updates)
		return harness.StartResult{SessionID: "thread-ask", Updates: updates, PromptSent: true}, nil
	}}
	boot := func() (*askProcess, *agent.Service) {
		p := &askProcess{agentConversations: agentConversations{svc: chatSvc}}
		return p, agent.NewService(agent.Config{Live: noopPublisher{}, Conversations: p, Targets: askComputers{s.offline}, Harnesses: harnesstest.Registry(client), Logger: slog.New(slog.DiscardHandler)})
	}
	process, agents := boot()
	reboot := func() {
		process.dead.Store(true)
		process, agents = boot()
		require.NoError(t, chatSvc.FailInterruptedAsks(t.Context()))
	}

	channel, err := chatSvc.CreateChannel(as(uOwner), "workspace-default", uOwner, fmt.Sprintf("ask-%d", w.stories))
	require.NoError(t, err)
	q, err := chatSvc.AskAgent(as(uOwner), channel.ID, uOwner, uWriter, "How does the API page?")
	require.NoError(t, err)
	late := w.decide(t, s, q.ID)
	if !late && strings.HasPrefix(s.decision, "agree") {
		if s.meanwhile == "a restart before the turn" {
			reboot()
		}
		w.deliver(t, agents, q.ID)
		time.Sleep(s.turnTakes / 2)
		switch s.meanwhile {
		case "a restart during the turn":
			reboot()
		case "the asker withdraws it":
			require.NoError(t, chatSvc.DeleteMessage(as(uOwner), q.ID, uOwner))
		}
		time.Sleep(s.turnTakes + time.Minute)
		if end := w.read(t, channel.ID, q.ID); s.turn != "" && (end.status == chat.AskAccepted || end.status == chat.AskExpired) {
			return fmt.Sprintf("nothing is answering the ask any more and it reads %s, with no word why", end.status)
		}
	}
	// Past the ask's own limit, and past how long a turn may say nothing.
	time.Sleep(chat.AskTimeout + 16*time.Minute)
	synctest.Wait()
	if wrong := w.read(t, channel.ID, q.ID).wrong(s); wrong != "" {
		return wrong
	}
	if _, err := chatSvc.AskAgent(as(uWriter), channel.ID, uWriter, uOwner, "And yours?"); err != nil {
		return fmt.Sprintf("the ask is over and still holds the next one back: %v", err)
	}
	return ""
}

// decide has the member do as s says once they get to it, and reports whether they were past the ask's limit.
func (w *askWorld) decide(t *testing.T, s askStory, askID string) bool {
	time.Sleep(s.decided)
	chatSvc, err := w.svc.chatSvc, error(nil)
	switch s.decision {
	case "agree", "decline":
		_, err = chatSvc.DecideAsk(identitytest.OwnDevice(onDevice(uWriter)), askID, uWriter, s.decision == "agree")
	case "agree and lose the connection":
		ctx, hangUp := context.WithCancel(onDevice(uWriter))
		dropped := chat.NewService(lostOnceDecided{w.store.Chat, hangUp}, nil)
		dropped.SetGate(w.svc.accessSvc)
		if _, err = dropped.DecideAsk(identitytest.OwnDevice(ctx), askID, uWriter, true); errors.Is(err, context.Canceled) {
			err = nil // Their browser is gone; what they did to the ask is what counts.
		}
	case "withdraw":
		err = chatSvc.DeleteMessage(as(uOwner), askID, uOwner)
	}
	late := s.decided >= chat.AskTimeout && s.decision != "withdraw" && s.decision != "nothing"
	if late {
		require.ErrorIs(t, err, apperrs.ErrConflict)
	}
	if !late {
		require.NoError(t, err)
	}
	return late
}

// answer is the provider's side of the answering turn.
func (s askStory) answer(ctx context.Context, updates chan<- harness.Update) {
	defer close(updates)
	if s.turn == "" {
		<-ctx.Done()
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(s.turnTakes):
	}
	result := harness.TurnResult{State: harness.TurnDone}
	switch s.turn {
	case "reply":
		updates <- harness.Update{Snapshot: &harness.Snapshot{Text: "It pages by cursor."}}
	case "error":
		result = harness.TurnResult{State: harness.TurnError, LastError: "the provider ran out of credit"}
	case "stopped":
		result = harness.TurnResult{State: harness.TurnInterrupted}
	}
	updates <- harness.Update{Terminal: &result}
}

// deliver hands the answering turn's request to the agent, as the relay does until a handler has taken it.
func (w *askWorld) deliver(t *testing.T, agents *agent.Service, askID string) {
	var ev eventbus.Event
	var payload string
	err := w.db.QueryRow(`SELECT id, topic, payload FROM outbox WHERE topic = ? AND json_extract(payload, '$.ask_id') = ?`, chat.TopicMessageCreated, askID).Scan(&ev.ID, &ev.Topic, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	require.NoError(t, err)
	ev.Payload = json.RawMessage(payload)
	require.NoError(t, agents.HandleMessageCreated(t.Context(), ev))
}

// askEnd is what the conversation shows of an ask: its status, "withdrawn" once deleted, and what was said after it.
type askEnd struct {
	status                      chat.AskStatus
	answers, unmarked, failures int
}

func (w *askWorld) read(t *testing.T, channelID, askID string) askEnd {
	messages, err := w.svc.chatSvc.ListMessages(as(uOwner), channelID, uOwner, 100)
	require.NoError(t, err)
	end := askEnd{status: "withdrawn"}
	for _, m := range messages {
		switch {
		case m.ID == askID:
			if m.DeletedAt == nil {
				end.status = m.Ask.Status
			}
		case m.AuthorKind == chat.AuthorAgent:
			end.answers++
			if m.Via != chat.ViaAskReply {
				end.unmarked++
			}
		case m.AuthorKind == chat.AuthorSystem && strings.Contains(m.Body, "could not answer the agent's question"):
			end.failures++
		}
	}
	return end
}

func (e askEnd) wrong(s askStory) string {
	if e.unmarked > 0 {
		return "the answer does not say that no person wrote it"
	}
	ok := false
	switch e.status {
	case chat.AskAsked, chat.AskAccepted:
		return fmt.Sprintf("the ask still reads %s long past its limit", e.status)
	case chat.AskReplied:
		ok = e.answers == 1 && e.failures == 0
	case chat.AskFailed:
		ok = e.answers == 0 && e.failures == 1
	case "withdrawn":
		// The turn under way when the question went may still say what it found.
		ok = e.answers <= 1 && e.answers+e.failures <= 1
	default:
		ok = e.answers == 0 && e.failures == 0
	}
	if !ok {
		return fmt.Sprintf("the ask reads %s beside %d answers and %d notes that it failed", e.status, e.answers, e.failures)
	}
	return ""
}

// TestAsk_WhateverHappensToItsAnswer_ReachesItsTrueEnd: a question one member's agent asked another's never stays open
// past its limit, says what became of it, and stops holding back the next one, whether the member agrees, declines or
// says nothing, the answering turn replies, fails, is stopped or goes quiet, and the server restarts at any point.
func TestAsk_WhateverHappensToItsAnswer_ReachesItsTrueEnd(t *testing.T) {
	t.Parallel()
	w := newAskWorld(t)
	rapid.Check(t, func(rt *rapid.T) {
		for range rapid.IntRange(1, 3).Draw(rt, "asks") {
			if wrong := w.tell(t, drawAskStory(rt)); wrong != "" {
				rt.Fatal(wrong)
			}
		}
	})
}

// TestAsk_StoriesThatOnceEndedWrong are cases the property above found, shrunk.
func TestAsk_StoriesThatOnceEndedWrong(t *testing.T) {
	t.Parallel()
	w := newAskWorld(t)
	for name, s := range map[string]askStory{
		"the member's connection drops as they agree":                      {decision: "agree and lose the connection", turn: "reply"},
		"a restart ends the ask, then hands over the request to answer it": {decision: "agree", turn: "reply", meanwhile: "a restart before the turn"},
		"the asker withdraws the question while the agent is answering it": {decision: "agree", turn: "reply", turnTakes: 4 * time.Minute, meanwhile: "the asker withdraws it"},
	} {
		assert.Empty(t, w.tell(t, s), name)
	}
}
