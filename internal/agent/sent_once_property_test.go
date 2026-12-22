package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
)

// sentOnceWorld is one ticket thread whose Agent turns stay open until the case ends them, so mentions land in any overlap.
type sentOnceWorld struct {
	svc     *Service
	conv    *fakeConversations
	clock   atomic.Int64
	refuses bool
	started chan chan harness.Update
	// open are the turns still running, and what each is waited on by.
	open []heldTurn
	// sent is every prompt the harness took, one after the other; posted every message by its unique body.
	sent   strings.Builder
	posted []string
}

type heldTurn struct {
	updates chan harness.Update
	done    chan struct{}
}

func newSentOnceWorld() *sentOnceWorld {
	w := &sentOnceWorld{started: make(chan chan harness.Update, 1)}
	w.conv = newFakeConversations(Conversation{ID: "conv-1", IsTicketThread: true, TicketID: "t-1"})
	w.conv.now = w.now
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, target harness.Target, _ string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		if w.refuses {
			return harness.StartResult{}, errors.New("the provider is unreachable")
		}
		prompt := prompts.Incremental
		if target.SessionID == "" {
			prompt = prompts.Full
		}
		w.sent.WriteString(prompt)
		updates := make(chan harness.Update)
		w.started <- updates
		return harness.StartResult{SessionID: "thread-1", Updates: updates, PromptSent: true}, nil
	}}
	w.svc = NewService(Config{Conversations: w.conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client),
		Tickets: &fakeTickets{ticket: Ticket{ProjectID: "proj-1", Key: "NEX-1", Title: "Login broken"}}, Live: &fakeLive{}, Now: w.now})
	return w
}

// now is a clock that moves only when the case says so, since a message is stored to the second and several can share one.
func (w *sentOnceWorld) now() time.Time {
	return time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC).Add(time.Duration(w.clock.Load()) * time.Second)
}

func (w *sentOnceWorld) post(author, text string) string {
	body := fmt.Sprintf("%s number %03d", text, len(w.posted))
	w.conv.mu.Lock()
	defer w.conv.mu.Unlock()
	w.conv.history = append(w.conv.history, ConversationMessage{AuthorID: author, AuthorKind: "user", Body: body, CreatedAt: w.now()})
	w.posted = append(w.posted, body)
	return body
}

// mention has the Agent asked, and returns once the turn is under way, or over because the harness refused it.
func (w *sentOnceWorld) mention(refused bool) {
	body, done := w.post("u-1", "@Agent look"), make(chan struct{})
	w.refuses = refused
	go func() {
		defer close(done)
		w.svc.RunTurn(context.Background(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: body})
	}()
	if refused {
		<-done
		return
	}
	updates := <-w.started
	// A turn that takes an update has recorded its session and how far the history went.
	updates <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Summary: "Read main.go"}}
	w.open = append(w.open, heldTurn{updates: updates, done: done})
}

func (w *sentOnceWorld) end(at int) {
	turn := w.open[at]
	w.open = append(w.open[:at:at], w.open[at+1:]...)
	turn.updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m", Text: "Done."}}
	turn.updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
	close(turn.updates)
	<-turn.done
}

// TestRunTurn_AnyOverlapOfMentionsAndTurns_SendsEachMessageOnce posts messages, mentions the Agent, has the harness refuse
// some of them and ends turns in any order: by the last mention its session has been given every message exactly once.
func TestRunTurn_AnyOverlapOfMentionsAndTurns_SendsEachMessageOnce(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		w := newSentOnceWorld()
		for _, step := range rapid.SliceOfN(rapid.SampledFrom([]string{"post", "mention", "refused", "end", "a second passes"}), 1, 12).Draw(rt, "steps") {
			switch step {
			case "a second passes":
				w.clock.Add(1)
			case "post":
				w.post("u-2", "a note")
			case "mention", "refused":
				w.mention(step == "refused")
			case "end":
				if len(w.open) > 0 {
					w.end(rapid.IntRange(0, len(w.open)-1).Draw(rt, "turn"))
				}
			}
		}
		w.mention(false)
		for len(w.open) > 0 {
			w.end(0)
		}
		for _, body := range w.posted {
			if n := strings.Count(w.sent.String(), body); n != 1 {
				rt.Fatalf("%q was sent %d times in:\n%s", body, n, w.sent.String())
			}
		}
	})
}
