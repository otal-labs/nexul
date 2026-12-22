package plays

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// askWorld is one run whose agent keeps asking, answered from pages that may be behind while another run comes and goes
// from the machine it shares, over any number of restarts.
type askWorld struct {
	f     *runnerFixture
	queue *busyQueue
	turn  agent.Observer
	asked int
	// read is what the queue read and has yet to send: it may sit up to 30 s on a hung computer first.
	read []*Trail
}

// busyQueue is lockedQueue where the run can move on between an answer's read of it and its sending.
type busyQueue struct {
	lockedQueue
	meanwhile func()
}

func (q *busyQueue) LockOfTrail(ctx context.Context, id string) (string, string, error) {
	if f := q.meanwhile; f != nil {
		q.meanwhile = nil
		f()
	}
	return q.lockedQueue.LockOfTrail(ctx, id)
}

const askedRun = "tr-1"

func answerTo(n int) harness.QuestionAnswer {
	return harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Text: fmt.Sprintf("req-%d", n)}}}
}

func newAskWorld() *askWorld {
	w := &askWorld{f: newRunnerFixture(), queue: &busyQueue{}}
	w.f.turns.hold, w.f.turns.done = true, make(chan struct{}, 1000)
	seedTrail(w.f, askedRun, TrailRunning, "th-1")
	w.restart()
	return w
}

func (w *askWorld) restart() {
	f, old := w.f, w.f.runner
	f.runner = NewRunner(RunnerConfig{Plays: f.plays, Trails: f.trails, Perm: f.perm, Targets: f.targets, Docs: f.locks, Rounds: f.rounds, Projects: old.projects, Harness: f.harness,
		Memories: f.mems, Threads: f.threads, Turns: f.turns, Live: f.live, Users: fakeUsers{}, Answers: f.answers, Queue: w.queue, Now: old.now})
	w.read, w.turn = nil, nil
	_ = f.runner.ResumeRunsAfterRestart(context.Background()) //nolint:errcheck // the fakes don't fail
	w.follow()
}

// follow has the harness take the newest turn, if a new one opened.
func (w *askWorld) follow() {
	synctest.Wait()
	if len(w.f.turns.reqs) == 0 {
		return
	}
	if o := w.f.turns.last().Observer; o != w.turn && w.f.runner.run(askedRun) == o {
		w.turn = o
		o.OnStarted("th-1")
	}
}

func (w *askWorld) ask(n int) {
	if w.turn != nil {
		w.turn.OnQuestion(harness.Question{RequestID: fmt.Sprintf("req-%d", n), Questions: []harness.QuestionItem{{ID: "q1", Text: "Go on?"}}})
	}
}

func (w *askWorld) close() {
	if w.turn != nil {
		w.turn.OnFinished(harness.TurnResult{State: harness.TurnDone}, "")
		synctest.Wait()
	}
}

// goneOn is a turn the harness closed, gone on with there, where the agent asks something new and that turn closes too.
func (w *askWorld) goneOn() {
	w.close()
	trail := w.f.trails.all()[0]
	w.f.runner.FollowThread(context.Background(), trail.ConversationID, "th-1", starter, trail.ComputerID, "")
	w.follow()
	w.asked++
	w.ask(w.asked)
	w.close()
}

func (w *askWorld) answer(n int) {
	_, _ = w.f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), askedRun, fmt.Sprintf("req-%d", n), answerTo(n)) //nolint:errcheck // refused is right for most
}

// steps are what can happen; the queue's read and its sending are apart, as they are while it sits on a hung computer.
var askSteps = map[string]func(w *askWorld){
	"the agent asks":             func(w *askWorld) { w.asked++; w.ask(w.asked) },
	"it asks the same again":     func(w *askWorld) { w.ask(max(w.asked, 1)) },
	"an answer":                  func(w *askWorld) { w.answer(w.asked) },
	"an answer from an old page": func(w *askWorld) { w.answer(w.asked - 1) },
	"it asks as an answer comes": func(w *askWorld) {
		w.queue.meanwhile = func() { w.asked++; w.ask(w.asked) }
		w.answer(w.asked)
	},
	"someone goes on with it in the harness": (*askWorld).goneOn,
	"someone does as an answer comes": func(w *askWorld) {
		w.queue.meanwhile = w.goneOn
		w.answer(w.asked)
	},
	"the machine is taken": func(w *askWorld) { w.queue.held.Store(true) },
	"the machine is free":  func(w *askWorld) { w.queue.held.Store(false) },
	"the queue reads":      func(w *askWorld) { w.read, _ = w.f.trails.ListAnsweredWaiting(context.Background()) }, //nolint:errcheck // the fake doesn't fail
	"the queue sends": func(w *askWorld) {
		for _, trail := range w.read {
			w.f.runner.goOn(context.Background(), &queuePass{now: fixedNow}, trail)
		}
	},
	"the harness closes the turn": (*askWorld).close,
	"the answer never arrived": func(w *askWorld) {
		if w.turn != nil {
			w.turn.OnFinished(harness.TurnResult{State: harness.TurnError, SessionGone: true}, "")
		}
	},
	"Nexul restarts": (*askWorld).restart,
}

// astray is an answer that went, or is kept, for another question than the one it was given to; "" for none.
func (w *askWorld) astray() string {
	f := w.f.turns
	for i, a := range f.answered {
		if to := a.Answers["q1"].Text; to != f.answeredTo[i] {
			return fmt.Sprintf("the answer to %s went out as the answer to %s", to, f.answeredTo[i])
		}
	}
	for _, r := range f.reqs {
		if r.Answer != nil && r.Answer.Answer.Answers["q1"].Text != r.Answer.RequestID {
			return fmt.Sprintf("the answer to %s started a turn as the answer to %s", r.Answer.Answer.Answers["q1"].Text, r.Answer.RequestID)
		}
	}
	if q := w.f.trails.all()[0].Question; q != nil && q.Answer != nil && q.Answer.Answers["q1"].Text != q.RequestID {
		return fmt.Sprintf("the answer to %s is kept for %s", q.Answer.Answers["q1"].Text, q.RequestID)
	}
	return ""
}

// However questions, answers, the machine it shares and restarts fall together, an answer reaches the question it was given
// to, or none: a "Yes" never agrees to whatever the agent asks next.
func TestAnswer_InWhateverOrder_ReachesOnlyItsOwnQuestion(t *testing.T) {
	names := slices.Sorted(maps.Keys(askSteps))
	rapid.Check(t, func(rt *rapid.T) {
		taken := rapid.Bool().Draw(rt, "another run has the machine")
		steps := rapid.SliceOfN(rapid.SampledFrom(names), 5, 20).Draw(rt, "steps")
		astray := ""
		synctest.Test(t, func(*testing.T) {
			w := newAskWorld()
			w.queue.held.Store(taken)
			for _, s := range append([]string{"the agent asks"}, steps...) {
				askSteps[s](w)
				w.follow()
			}
			astray = w.astray()
			w.f.turns.releaseAll()
		})
		if astray != "" {
			rt.Fatalf("%s\nafter: %v, with the machine taken: %v", astray, steps, taken)
		}
	})
}
