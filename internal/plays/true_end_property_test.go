package plays

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/t3clientv2"
	"github.com/otal-labs/nexul/internal/t3rpc"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

// endWorld is one ticket and its thread, run by one Nexul process at a time against one T3 Code that outlives them all.
type endWorld struct {
	t3     *t3rpctest.State
	fix    *runnerFixture
	thread *endThread
	proc   *endProc
	// mentions are the ids of the @Agent messages Nexul took; stopped the runs a Stop was accepted for since their last turn.
	mentions []string
	stopped  map[string]bool // false once a Continue set it going again
	// mustStop are those of them whose agent a Stop could reach: the computer was there then, and since.
	mustStop map[string]bool
	// mustEnd are, by T3's message id, the turns such a Stop was for whose run then went on.
	mustEnd map[string]bool
	// fresh are the runs and mentions asked for since the last Stop, which that Stop has nothing to do with.
	fresh map[string]bool
	// stops counts the Stops taken, so a click that was under way as one came is not taken for one after it.
	stops int
	// late is whether T3 ever took its time to begin a thread.
	late bool
	// longAway is whether the computer was away for the minute a boot waits, and refused an answer nobody could give.
	longAway bool
	// away is how long the computer was away in all: past the silence limit, a run may be given up on for it.
	away    time.Duration
	refused string
	// forgotten are the runs given up on while their computer was away that another restart then came over.
	forgotten map[string]bool
	// answered is, by run, the question that got its answer last, in Nexul or in T3 Code.
	answered map[string]string
	typed    int
	// app is whether someone has Nexul open, which is what brings T3's news; without it a boot has to get it right alone.
	app bool
	mu  sync.Mutex
}

// endProc is one Nexul process. Once dead it writes nothing more, whatever its goroutines still try.
type endProc struct {
	// sever ends its every connection to T3.
	sever func()
	// dieAtStop kills it once a Stop is on the run's row, before T3 hears of it.
	dieAtStop atomic.Bool
	runner    *Runner
	agent     *agent.Service
	stopping  chan struct{}
	cut       chan struct{}
	dead      atomic.Bool
	cancel    context.CancelFunc
}

var errDead = errors.New("the process is gone")

// endThread is the ticket's conversation as its row and messages keep it over a restart.
type endThread struct {
	*agentConvs
	mu           sync.Mutex
	thread, seen string
}

// ofProc is what one process sees of it.
type ofProc struct {
	*endThread
	p *endProc
}

func (c ofProc) write(f func()) error {
	if c.p.dead.Load() {
		return errDead
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	return nil
}

func (c ofProc) SetThread(_ context.Context, _, id string) error {
	return c.write(func() { c.thread = id })
}
func (c ofProc) MarkSeen(_ context.Context, _, seen string) error {
	return c.write(func() { c.seen = seen })
}

func (c ofProc) PostAgentReply(ctx context.Context, conv, via, body string, h []harness.Handoff) (string, error) {
	if c.p.dead.Load() {
		return "", errDead
	}
	return c.agentConvs.PostAgentReply(ctx, conv, via, body, h)
}

func (c ofProc) PostSystemMessage(ctx context.Context, conv, via, body string) error {
	if c.p.dead.Load() {
		return errDead
	}
	return c.agentConvs.PostSystemMessage(ctx, conv, via, body)
}

func (c ofProc) GetConversation(ctx context.Context, id string) (agent.Conversation, error) {
	conv, err := c.agentConvs.GetConversation(ctx, id)
	c.mu.Lock()
	defer c.mu.Unlock()
	conv.ThreadID, conv.SeenMarker = c.thread, c.seen
	return conv, err
}

func (c ofProc) ConversationByThread(ctx context.Context, threadID string) (agent.Conversation, error) {
	conv, err := c.GetConversation(ctx, "conv-ticket-"+ticketID)
	if conv.ThreadID != threadID || threadID == "" {
		return agent.Conversation{}, apperrs.ErrNotFound
	}
	return conv, err
}

func (c ofProc) ConversationsWithOpenTurns(ctx context.Context) ([]agent.Conversation, error) {
	conv, err := c.GetConversation(ctx, "conv-ticket-"+ticketID)
	if !strings.HasPrefix(conv.SeenMarker, "{") {
		return nil, err
	}
	return []agent.Conversation{conv}, err
}

// trailsOf is the runs' store as one process sees it.
type trailsOf struct {
	TrailRepo
	p *endProc
}

func (r trailsOf) CreateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	if r.p.dead.Load() {
		return errDead
	}
	return r.TrailRepo.CreateTrail(ctx, t, evts...)
}

func (r trailsOf) UpdateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	if r.p.dead.Load() {
		return errDead
	}
	err := r.TrailRepo.UpdateTrail(ctx, t, evts...)
	if r.p.dieAtStop.Load() && t.State.Active() && t.LastError != "" {
		r.p.dead.Store(true)
		r.p.sever()
	}
	return err
}

func (r trailsOf) ClaimTrail(ctx context.Context, id string, from, to TrailState) (bool, error) {
	if r.p.dead.Load() {
		return false, errDead
	}
	return r.TrailRepo.ClaimTrail(ctx, id, from, to)
}

// t3Targets resolves everything to the one computer T3 runs on.
type t3Targets struct {
	agentTargets
	t3 *t3rpctest.State
}

func (t t3Targets) target() (*pairing.ResolvedTarget, error) {
	if t.t3.IsAway() {
		return nil, &pairing.NotConfiguredError{Reason: pairing.ReasonOffline, Computer: "laptop"}
	}
	return &pairing.ResolvedTarget{Computer: pairing.Computer{ID: "c-1", Kind: harness.KindT3CodeV2, Name: "laptop", ServerURL: t.t3.URL(), BearerToken: "tok"},
		HarnessProjectID: "hp-1", Provider: "claudeAgent", Model: "model-1"}, nil
}

func (t t3Targets) ResolveTarget(context.Context, string, string) (*pairing.ResolvedTarget, error) {
	return t.target()
}

func (t t3Targets) ResolveConfirmedTarget(context.Context, string, pairing.ResolvedTarget) (*pairing.ResolvedTarget, error) {
	return t.target()
}

func (t t3Targets) ResolveTargetOverride(context.Context, string, string, string, string, string, []harness.OptionSetting) (*pairing.ResolvedTarget, error) {
	return t.target()
}

// t3Harness refuses a press while the computer is away, as pairing does.
type t3Harness struct {
	*fakeHarnessResolver
	t3 *t3rpctest.State
}

func (h t3Harness) ResolvePersonTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	if h.t3.IsAway() {
		return HarnessChoice{}, &HarnessRefusal{Reason: "offline", Computer: "laptop", Err: errors.New("laptop is offline")}
	}
	return h.fakeHarnessResolver.ResolvePersonTarget(ctx, userID, projectID, choice)
}

func newEndWorld(app bool) *endWorld {
	w := &endWorld{app: app, t3: t3rpctest.NewState(), fix: newRunnerFixture(), stopped: map[string]bool{}, fresh: map[string]bool{}, mustStop: map[string]bool{}, mustEnd: map[string]bool{}, answered: map[string]string{}, forgotten: map[string]bool{}, thread: &endThread{agentConvs: &agentConvs{ticketID: ticketID}}}
	w.fix.trails.terminal = nil
	w.fix.harness.resolved = HarnessChoice{ComputerID: "c-1", HarnessProjectID: "hp-1", Provider: "claudeAgent", Model: "model-1"}
	return w
}

// boot starts a process the way the server does: the chat turns and runs it finds under way first, then T3's news.
func (w *endWorld) boot() {
	ctx, cancel := context.WithCancel(context.Background())
	p := &endProc{stopping: make(chan struct{}), cut: make(chan struct{}), cancel: cancel}
	p.sever = sync.OnceFunc(func() { close(p.cut); w.t3.Drop() })
	quiet := slog.New(slog.DiscardHandler)
	client := t3clientv2.NewHarness(t3rpc.Options{HTTPClient: w.t3.Client(p.cut), Logger: quiet, RPCTimeout: 30 * time.Second, PingEvery: 24 * time.Hour})
	p.agent = agent.NewService(agent.Config{Conversations: ofProc{w.thread, p}, Targets: t3Targets{t3: w.t3}, Harnesses: map[harness.Kind]harness.Client{harness.KindT3CodeV2: client},
		Tickets: agentTickets{}, Live: agentLive{}, Shutdown: p.stopping, Logger: quiet})
	f := w.fix
	p.runner = NewRunner(RunnerConfig{Plays: f.plays, Trails: trailsOf{f.trails, p}, Perm: f.perm, Targets: f.targets, Docs: f.locks, Rounds: f.rounds, Projects: f.runner.projects,
		Harness: t3Harness{f.harness, w.t3}, Memories: f.mems, Threads: f.threads, Turns: p.agent, Live: f.live, Users: fakeUsers{}, Shutdown: p.stopping, Logger: quiet})
	p.agent.SetFollower(p.runner)
	_ = p.agent.ResumeTurnsAfterRestart(ctx) //nolint:errcheck // the fakes don't fail
	_ = p.runner.ResumeRunsAfterRestart(ctx) //nolint:errcheck // the fakes don't fail
	go func() {
		for w.app && ctx.Err() == nil {
			conn, err := client.WatchSessions(ctx, harness.Session{ServerURL: w.t3.URL(), BearerToken: "tok"}, func(u harness.SessionUpdate) { p.agent.OnSessionUpdate(starter, "c-1", u) })
			if err == nil {
				select {
				case <-conn.Done():
				case <-ctx.Done():
				}
				_ = conn.Close() //nolint:errcheck // it is over either way
			}
			time.Sleep(time.Second)
		}
	}()
	go p.runner.RunQuestions(ctx)
	// What the run queue does for an answer that waits for its computer; the queue itself has its own tests.
	go func() {
		for ctx.Err() == nil {
			_ = p.runner.resumeAnswered(ctx, &queuePass{now: time.Now()}) //nolint:errcheck // the fakes don't fail
			if !wake.Sleep(ctx, heldRetry, p.runner.kick) {
				return
			}
		}
	}()
	w.proc = p
}

// exit ends the process: stop is an ordinary shutdown, which closes the way to T3 first and lives on for a while; without
// it the process is killed.
func (w *endWorld) exit(stop bool) {
	p := w.proc
	for _, tr := range w.fix.trails.all() {
		if givenUp(tr) {
			w.forgotten[tr.ID] = true
		}
	}
	if stop {
		close(p.stopping)
		p.sever()
		time.Sleep(2 * time.Second)
	}
	p.dead.Store(true)
	p.cancel()
	p.sever()
}

func (w *endWorld) newest() *Trail {
	list, _ := w.fix.trails.ListTrailsByTarget(context.Background(), TargetTicket, ticketID) //nolint:errcheck // the fake doesn't fail
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func (w *endWorld) live() []t3rpctest.Run {
	return slices.DeleteFunc(w.t3.Runs(), func(r t3rpctest.Run) bool { return r.Status != "running" })
}

type endStep struct {
	what string
	wait time.Duration
}

// endSteps are what can happen. What a person asks for goes on beside the steps after it, as their click does.
var endSteps = map[string]func(w *endWorld){
	"press": func(w *endWorld) {
		p, stops := w.proc, w.stops
		go func() {
			if tr, err := p.runner.Run(ctxAs(starter), ticketRun()); err == nil {
				w.note(func() { w.fresh[tr.ID] = w.stops == stops })
			}
		}()
	},
	"Nexul is killed as Stop is pressed": func(w *endWorld) {
		w.proc.dieAtStop.Store(true)
		w.pressStop()
		w.exit(false)
		w.boot()
	},
	"continue":              (*endWorld).pressContinue,
	"stop":                  (*endWorld).pressStop,
	"mention":               (*endWorld).mention,
	"answer":                (*endWorld).answer,
	"someone answers in T3": (*endWorld).answerInT3,
	"someone types in T3": func(w *endWorld) {
		if runs := w.t3.Runs(); len(runs) > 0 {
			w.typed++
			w.t3.Type(runs[len(runs)-1].ThreadID, fmt.Sprintf("typed-%d", w.typed))
		}
	},
	"T3 asks": func(w *endWorld) {
		for _, r := range w.live() {
			w.t3.Ask(r.ID)
		}
	},
	"T3 works on":          func(*endWorld) {},
	"T3 finishes":          func(w *endWorld) { w.endAll("completed") },
	"T3 fails":             func(w *endWorld) { w.endAll("failed") },
	"T3 answers slowly":    func(w *endWorld) { w.t3.Slow(20 * time.Second) },
	"T3 is quick again":    func(w *endWorld) { w.t3.Slow(0); w.t3.Late(0) },
	"T3 starts late":       func(w *endWorld) { w.late = true; w.t3.Late(5 * time.Second) },
	"T3 quits":             func(w *endWorld) { w.t3.Down(true) },
	"T3 is up again":       func(w *endWorld) { w.t3.Down(false) },
	"prompts get lost":     func(w *endWorld) { w.t3.Lose(true) },
	"prompts arrive":       func(w *endWorld) { w.t3.Lose(false) },
	"the connection drops": func(w *endWorld) { w.t3.Drop() },
	"the computer goes away": func(w *endWorld) {
		w.note(func() { clear(w.mustStop); clear(w.mustEnd) })
		w.t3.Away(true)
	},
	"the computer is back": func(w *endWorld) { w.t3.Away(false) },
	"restart":              func(w *endWorld) { w.exit(true); w.boot() },
	"crash": func(w *endWorld) {
		// A reply is posted, then noted: a kill in the instant between shows it twice, which nothing in Nexul can tell.
		synctest.Wait()
		w.exit(false)
		w.boot()
	},
}

func (w *endWorld) do(s endStep) {
	endSteps[s.what](w)
	if w.t3.IsAway() {
		w.longAway = w.longAway || s.wait >= 50*time.Second
		w.away += s.wait
	}
	w.pass(s.wait)
}

// note writes down what a click came to, which it learns beside the story.
func (w *endWorld) note(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func (w *endWorld) endAll(status string) {
	for _, r := range w.live() {
		w.t3.End(r.ID, status)
	}
}

func (w *endWorld) pressContinue() {
	p, tr, stops := w.proc, w.newest(), w.stops
	if tr == nil || tr.State.Active() {
		return
	}
	before, _ := tr.promptID()
	go func() {
		_, err := p.runner.Continue(ctxAs(starter), tr.ID, "One more thing.", ViaWeb)
		w.note(func() {
			if err == nil && w.stops == stops {
				w.stopped[tr.ID], w.fresh[tr.ID] = false, true
				w.mustEnd["nexul-"+before] = w.mustStop[tr.ID]
				delete(w.mustStop, tr.ID)
			}
		})
	}()
}

func (w *endWorld) pressStop() {
	tr := w.newest()
	if tr == nil {
		return
	}
	if _, err := w.proc.runner.Stop(ctxAs(starter), tr.ID); err != nil {
		return
	}
	w.note(func() {
		// What was asked for as the Stop went out may be reached by it; what comes after may not.
		clear(w.fresh)
		w.stops++
		// Known limit: a run continued on a thread T3 has yet to begin has a prompt there that the look for it gives up on.
		_, again := w.stopped[tr.ID]
		w.stopped[tr.ID], w.mustStop[tr.ID] = true, !w.t3.IsAway() && (!again || !w.late)
	})
	// A Stop is kept once its turn has ended; a kill in the same instant is before that.
	synctest.Wait()
}

func (w *endWorld) mention() {
	// News read in the very instant a mention starts can take the mention for its own; that instant is left out.
	synctest.Wait()
	id := fmt.Sprintf("m-%d", len(w.mentions))
	w.mentions = append(w.mentions, id)
	w.note(func() { w.fresh[id] = true })
	go w.proc.agent.RunTurn(context.Background(), agent.TurnRequest{ConversationID: "conv-ticket-" + ticketID, ViaUserID: starter, RequestBody: "@Agent look", RequestMessageID: id, Queue: true, Silence: 15 * time.Minute})
	// Nexul has a mention once its turn began; a kill in the same instant is before that.
	synctest.Wait()
}

func (w *endWorld) answer() {
	p, tr := w.proc, w.newest()
	if tr == nil || tr.State != TrailWaiting {
		return
	}
	go func() {
		_, err := p.runner.Answer(identitytest.OwnDevice(onDevice(starter)), tr.ID, tr.Question.RequestID, harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"go": {Text: "yes"}}})
		w.note(func() {
			if errors.Is(err, apperrs.ErrInvalid) && !w.t3.IsAway() {
				w.refused = err.Error()
			}
			if err == nil && !p.dead.Load() {
				w.answered[tr.ID] = tr.Question.RequestID
				// It goes on by this, if someone's turn in T3 had reopened it after a Stop.
				delete(w.mustStop, tr.ID)
			}
		})
	}()
}

func (w *endWorld) answerInT3() {
	tr := w.newest()
	// After a restart nobody follows a run that waits, until someone in Nexul brings the news of its thread, which a mention
	// under way there keeps to itself.
	heard := tr != nil && tr.State == TrailWaiting && (w.app && len(w.mentions) == 0 || w.proc.runner.run(tr.ID) != nil)
	answered := w.t3.Answer()
	synctest.Wait()
	if answered && heard {
		w.note(func() { w.answered[tr.ID] = tr.Question.RequestID })
	}
}

// pass lets d go by while the agents in T3 work, so none reads as stalled.
func (w *endWorld) pass(d time.Duration) {
	for ; d > time.Minute; d -= time.Minute {
		time.Sleep(time.Minute)
		w.t3.Work()
	}
	time.Sleep(d)
	w.t3.Work()
}

// settle lets everything in T3 run to its end with nothing in the way, and waits out Nexul's longest patience. It returns
// a stopped agent still at work by then, "" for none.
func (w *endWorld) settle() (wrong string) {
	w.t3.Away(false)
	w.t3.Down(false)
	w.t3.Lose(false)
	w.t3.Slow(0)
	w.t3.Late(0)
	w.pass(3 * time.Minute)
	w.note(func() {
		for id := range w.mustStop {
			if w.mustStop[id] && w.lastOf(id).Status == "running" {
				wrong = fmt.Sprintf("run %s was stopped, and its agent works on", id)
			}
		}
		for _, r := range w.t3.Runs() {
			if w.mustEnd[r.MessageID] && r.Status == "running" {
				wrong = fmt.Sprintf("%s was stopped before its run went on, and its agent works on", r.MessageID)
			}
		}
	})
	for range 30 {
		w.endAll("completed")
		w.pass(time.Minute)
	}
	if slices.ContainsFunc(w.fix.trails.all(), func(tr *Trail) bool { return tr.State == TrailWaiting }) {
		time.Sleep(QuestionLimit + time.Minute)
	}
	return wrong
}

// lastOf is the newest turn T3 has of the run. One before it, given up on while its computer was away, a Stop doesn't reach.
func (w *endWorld) lastOf(trailID string) (last t3rpctest.Run) {
	for _, r := range w.t3.Runs() {
		if strings.HasPrefix(r.MessageID, "nexul-"+trailID) {
			last = r
		}
	}
	return last
}

// wrong is what Nexul shows that is not so, once everything has had its time; "" for nothing.
func (w *endWorld) wrong() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refused != "" {
		return "an answer to a waiting run was refused: " + w.refused
	}
	for _, tr := range w.fix.trails.all() {
		if says := w.wrongRun(tr); says != "" {
			return says
		}
	}
	for id, fresh := range w.fresh {
		if r := w.askedLast(id); fresh && (r.Status == "interrupted" || r.Status == "cancelled") && !w.stalled() {
			return fmt.Sprintf("%s was asked for after the last Stop, and its agent was stopped", r.MessageID)
		}
	}
	return w.wrongMention()
}

// askedLast is T3's turn for the latest that was asked of a run, or for a mention.
func (w *endWorld) askedLast(id string) t3rpctest.Run {
	message := id
	if tr, err := w.fix.trails.GetTrail(context.Background(), id); err == nil {
		message, _ = tr.promptID()
	}
	for _, r := range w.t3.Runs() {
		if r.MessageID == "nexul-"+message {
			return r
		}
	}
	return t3rpctest.Run{}
}

// stalled is whether a run may have been given up on as silent, which stops every turn on the ticket.
func (w *endWorld) stalled() bool {
	return w.away > 0 || slices.ContainsFunc(w.fix.trails.all(), func(tr *Trail) bool { return strings.HasPrefix(tr.LastError, stalledError) })
}

// wrongMention is a mention T3 answered whose reply is missing or doubled, or one that never got there with nothing saying so.
func (w *endWorld) wrongMention() string {
	runs := map[string]t3rpctest.Run{}
	for _, r := range w.t3.Runs() {
		if _, twice := runs[r.MessageID]; twice {
			return fmt.Sprintf("T3 was sent %s twice", r.MessageID)
		}
		runs[r.MessageID] = r
	}
	replies, notes := w.thread.snapshot()
	count := func(text string) (n int) {
		for _, r := range replies {
			n += strings.Count(r+"\n", text+"\n")
		}
		return n
	}
	for _, id := range w.mentions {
		run, had := runs["nexul-"+id]
		// Known limit: a run that news of a mention given up on reopened knows no turn of its own, so a restart then has it
		// follow the thread's newest, and that one's reply can show twice.
		shows := count("Reply of " + run.ID)
		doubled := shows > 1 && w.away < 10*time.Minute
		if had && run.Status == "completed" && (doubled || shows != 1 && !w.excused(notes)) {
			return fmt.Sprintf("mention %s finished in T3 and its reply shows %d times", id, shows)
		}
		if !had && len(notes) == 0 {
			return fmt.Sprintf("mention %s never reached T3, and nothing says so", id)
		}
	}
	return ""
}

// excused is whether the thread says why a reply may be missing. A Stop, or a run given up on as silent with its computer
// away, reaches every turn on the ticket. With nobody in Nexul the reply from a computer that was away waits for someone to
// open it, and one given up on past the silence limit is news only while nothing else happened on the ticket.
func (w *endWorld) excused(notes []string) bool {
	unheard := !w.app || w.away >= 10*time.Minute && len(w.mentions)+len(w.fix.trails.all())+w.typed > 1
	return slices.ContainsFunc(notes, func(n string) bool {
		gone := strings.Contains(n, "is offline") || strings.Contains(n, "computer is back") || strings.Contains(n, "Agent turn failed")
		return (gone && unheard) || (n == "Agent turn interrupted." && (len(w.stopped) > 0 || w.away > 0))
	})
}

// givenUp is a run failed because its computer was away when a boot looked for it.
func givenUp(tr *Trail) bool {
	return tr.State == TrailFailed && (strings.Contains(tr.LastError, "is offline") || strings.Contains(tr.LastError, "no route"))
}

// movedOn is a run whose end is not its last turn's in T3, and rightly.
func (w *endWorld) movedOn(tr *Trail) bool {
	// What someone types on a run's thread becomes that run's next turn, and a person's Stop outranks T3. A run given up on
	// while its computer was away is followed again once that computer is heard, which takes someone in Nexul; after another
	// restart only news brings it back, while its thread is the ticket's latest (ADR 0127).
	moved := w.thread.thread != tr.HarnessSessionID || slices.ContainsFunc(w.fix.trails.all(), func(o *Trail) bool { return o.ID > tr.ID && o.ConversationID != "" })
	unheard := w.longAway && givenUp(tr) && (moved || !w.app || w.forgotten[tr.ID])
	unheard = unheard || w.away >= 10*time.Minute && strings.HasPrefix(tr.LastError, stalledError)
	_, stopped := w.stopped[tr.ID]
	// A mention given up on past the silence limit is news like what someone types there (ADR 0127).
	news := w.typed > 0 || w.away >= 10*time.Minute && len(w.mentions) > 0
	return news || stopped || strings.HasPrefix(tr.LastError, "stopped by") || unheard
}

// wrongRun is what the run shows that T3 does not say of its last turn there.
func (w *endWorld) wrongRun(tr *Trail) string {
	if tr.State.Active() {
		return fmt.Sprintf("run %s still shows %s", tr.ID, tr.State)
	}
	if w.movedOn(tr) {
		return ""
	}
	prompt, _ := tr.promptID()
	last := w.lastOf(tr.ID)
	arrived := last.MessageID == "nexul-"+prompt
	// Known limit: news of an earlier run on the thread, given up on and past another restart, is taken for the newest run's.
	if last.ID == "" && tr.State == TrailDone && len(w.forgotten) == 0 {
		return fmt.Sprintf("run %s shows done, and T3 never had its prompt", tr.ID)
	}
	// Its latest message never got there, which is no less true than how the turn before it ended.
	if !arrived && (tr.State != TrailDone || last.ID == "") {
		return ""
	}
	truth := map[string]TrailState{"completed": TrailDone, "failed": TrailFailed, "interrupted": TrailInterrupted, "cancelled": TrailInterrupted}
	if tr.LastError == unansweredReason && w.answered[tr.ID] == tr.Question.RequestID {
		return fmt.Sprintf("run %s ended for want of an answer it was given", tr.ID)
	}
	if tr.LastError == unansweredReason {
		return ""
	}
	if tr.State != truth[last.Status] {
		return fmt.Sprintf("run %s shows %s (%s), and in T3 it %s", tr.ID, tr.State, tr.LastError, last.Status)
	}
	return ""
}

// endScenes are the moments runs were lost in, by what they turn on, each a few steps that need one another; "|" is a wait
// the story draws.
var endScenes = map[string][][]string{
	"a restart while the prompt is on its way": {
		{"T3 answers slowly", "press|", "restart|", "T3 is quick again"},
		{"T3 answers slowly", "press|", "crash|", "T3 is quick again"},
		{"T3 answers slowly", "mention|", "restart|", "T3 finishes|", "T3 is quick again"},
		{"T3 starts late", "press|", "restart|", "restart|", "T3 is quick again"},
		{"prompts get lost", "press|", "restart|", "restart|", "prompts arrive"},
		{"T3 answers slowly", "press|", "the connection drops|", "T3 is quick again"},
		{"press|", "restart|", "the connection drops|"},
	},
	"a stop": {
		{"T3 answers slowly", "press|", "stop|", "restart|", "T3 is quick again"},
		{"T3 answers slowly", "press|", "stop|", "crash|", "T3 is quick again"},
		{"T3 answers slowly", "press|", "stop|", "T3 is quick again"},
		{"T3 answers slowly", "mention|", "stop|", "T3 is quick again"},
		{"T3 starts late", "press|", "stop", "restart|", "T3 is quick again"},
		{"T3 starts late", "press|", "stop|", "crash|", "T3 is quick again"},
		{"press|", "restart", "stop|"},
		{"press|", "restart", "stop", "restart|"},
		{"press|", "T3 quits", "restart 7s", "T3 is up again|", "T3 answers slowly", "mention|", "stop|", "T3 is quick again", "restart|"},
		{"press|", "stop|", "continue|"},
		{"press|", "T3 quits", "stop|", "T3 finishes", "T3 is up again", "continue|"},
		{"press|", "mention 1s", "T3 quits", "T3 finishes 2s", "T3 is up again 1s", "stop|", "mention|"},
		{"press|", "mention 1s", "T3 quits", "T3 finishes 2s", "T3 is up again 1s", "stop|", "press|"},
		{"press|", "Nexul is killed as Stop is pressed|"},
		{"press|", "T3 asks|", "Nexul is killed as Stop is pressed|", "answer|"},
		{"press|", "T3 asks|", "restart|", "stop|"},
		{"press|", "T3 asks|", "crash|", "stop|"},
	},
	"the computer is away": {
		{"press|", "T3 quits", "restart 7s", "T3 is up again|"},
		{"press|", "the computer goes away 5m", "T3 finishes|", "the computer is back|"},
		{"press|", "the computer goes away", "restart 20s", "the computer is back|"},
		{"press|", "the computer goes away", "restart 90s", "T3 finishes|", "the computer is back|"},
		{"T3 answers slowly", "mention|", "the computer goes away 5m", "T3 is quick again", "T3 finishes|", "the computer is back|"},
		{"mention|", "restart 1s", "the computer goes away 90s", "press|", "the computer is back|"},
	},
	"a prompt given up on": {
		{"prompts get lost", "press|", "the computer goes away", "restart 90s", "prompts arrive", "the computer is back|", "restart|", "mention|"},
		{"prompts get lost", "press|", "the computer goes away", "restart 90s", "prompts arrive", "the computer is back|", "mention|", "restart|"},
		{"T3 answers slowly", "mention|", "the computer goes away 20m", "T3 is quick again", "T3 finishes|", "the computer is back|"},
	},
	"a mention beside a run": {
		{"press", "mention", "restart|", "T3 finishes|", "T3 finishes|"},
		{"press", "mention", "the computer goes away", "restart 90s", "T3 finishes|", "the computer is back|"},
		{"press|", "mention|", "restart|"},
		{"press|", "mention|", "crash|", "T3 finishes|"},
		{"press|", "mention|", "T3 finishes", "T3 finishes", "the connection drops|"},
		{"press", "mention|", "T3 finishes", "T3 finishes", "the connection drops|"},
		{"press|", "mention|", "the computer goes away", "restart 90s", "T3 finishes|", "the computer is back|"},
	},
	"a question": {
		{"press|", "T3 asks|", "answer|"},
		{"press|", "T3 asks|", "someone answers in T3|", "T3 finishes|"},
		{"press|", "T3 asks|", "restart|", "someone answers in T3|"},
		{"press|", "T3 asks|", "restart|", "someone answers in T3|", "answer|", "T3 fails|"},
		{"press|", "T3 asks|", "T3 finishes|", "answer|"},
		{"press|", "T3 asks|", "T3 finishes|", "T3 answers slowly", "answer|", "mention|", "stop|", "T3 is quick again"},
		{"press|", "T3 asks|", "T3 finishes|", "answer|", "restart|"},
		{"press|", "T3 asks|", "T3 finishes 7s", "T3 answers slowly", "answer 1s", "restart", "the computer goes away 90s", "T3 is quick again", "the computer is back 90s"},
	},
	"its ordinary end": {
		{"press|", "T3 works on 20m", "T3 finishes|"},
		{"someone types in T3|", "restart|"},
		{"continue|", "restart|"},
		{"T3 finishes|"}, {"T3 fails|"}, {"press|"}, {"mention|"}, {"stop|"},
	},
}

// drawStory strings one to three scenes together, at least one of them about the subject.
func drawStory(rt *rapid.T, about string) []endStep {
	wait := rapid.SampledFrom([]time.Duration{0, 5 * time.Millisecond, time.Second, 7 * time.Second})
	subjects := slices.Sorted(maps.Keys(endScenes))
	var steps []endStep
	n := rapid.IntRange(1, 3).Draw(rt, "scenes")
	first := rapid.IntRange(0, n-1).Draw(rt, "the one about it")
	for i := range n {
		subject := about
		if i != first {
			subject = rapid.SampledFrom(subjects).Draw(rt, "subject")
		}
		for _, s := range rapid.SampledFrom(endScenes[subject]).Draw(rt, "scene") {
			steps = append(steps, sceneStep(s, func() time.Duration { return wait.Draw(rt, "wait") }))
		}
	}
	return steps
}

func sceneStep(s string, draw func() time.Duration) endStep {
	if what, drawn := strings.CutSuffix(s, "|"); drawn {
		return endStep{what, draw()}
	}
	if i := strings.LastIndex(s, " "); i > 0 {
		if d, err := time.ParseDuration(s[i+1:]); err == nil {
			return endStep{s[:i], d}
		}
	}
	return endStep{what: s}
}

// tellOneIn has the property tell only every so many of the stories rapid would draw.
var tellOneIn = 1

// Whatever happens to a run or a mention, a restart at any moment included, it reaches an end, and the true one: what T3
// Code says became of it. Nothing is sent twice, a stopped agent stops and nothing asked for after it does, and every
// mention gets its reply or a word.
func TestRuns_WhateverHappensToThem_ReachTheirTrueEnd(t *testing.T) {
	for about := range endScenes {
		t.Run(about, func(t *testing.T) {
			t.Parallel()
			drawn, failed := 0, false
			rapid.Check(t, func(rt *rapid.T) {
				// Once one has gone wrong, rapid is shrinking it and needs every answer.
				if drawn++; drawn%tellOneIn != 0 && !failed {
					return
				}
				app := rapid.Bool().Draw(rt, "someone has Nexul open")
				steps := drawStory(rt, about)
				if wrong := tellStory(t, app, steps); wrong != "" {
					failed = true
					rt.Fatalf("%s\nafter: %v, with Nexul open: %v", wrong, steps, app)
				}
			})
		})
	}
}

// tellStory plays the steps and returns what came out wrong, for its caller to report outside the clock's own goroutine,
// where rapid can shrink the story.
func tellStory(t *testing.T, app bool, steps []endStep) (wrong string) {
	synctest.Test(t, func(*testing.T) {
		w := newEndWorld(app)
		w.boot()
		for _, s := range steps {
			w.do(s)
		}
		wrong = w.settle()
		if wrong == "" {
			wrong = w.wrong()
		}
		w.exit(false)
		time.Sleep(time.Hour)
		w.t3.Close()
		time.Sleep(time.Minute)
	})
	return wrong
}

// The shrunk stories of what the property found, by what went wrong. Some need two things in one instant, so each is told
// a few times.
func TestRuns_StoriesThatWentWrong_ReachTheirTrueEnd(t *testing.T) {
	for name, tt := range map[string]struct {
		app   bool
		steps []string
	}{
		"a restart followed another turn of the thread as the run's own":       {false, []string{"mention", "press 1s", "restart 5ms", "the connection drops 5ms"}},
		"the run and a mention ended at once, and the reply showed twice":      {true, []string{"press 5ms", "mention", "T3 finishes", "T3 finishes", "the connection drops 1s"}},
		"a run stopped on its question after a restart left the agent waiting": {false, []string{"press 5ms", "T3 asks 1s", "restart 1s", "stop"}},
		"a reply given up on was taken for the thread's past":                  {true, []string{"T3 answers slowly", "mention 1s", "the computer goes away 20m", "T3 finishes", "the computer is back"}},
		"a run given up on stayed failed when its computer was back":           {true, []string{"press 1s", "mention 1s", "the computer goes away", "restart 90s", "T3 finishes", "the computer is back"}},
		"a boot tried T3 Code once":                                            {false, []string{"press 1s", "T3 quits", "restart 7s", "T3 is up again"}},
		"a connection lost as T3 took the prompt failed the run":               {false, []string{"T3 answers slowly", "press 1s", "the connection drops", "T3 is quick again"}},
		"a Stop while a boot looked for the run reached only a mention":        {false, []string{"press 1s", "T3 quits", "restart 7s", "T3 is up again", "T3 answers slowly", "mention 1s", "stop"}},
		"a prompt that never arrived was followed as if it had": {true, []string{"prompts get lost", "press 1s", "restart 7s", "restart 5ms", "prompts arrive", "the computer goes away", "restart 90s",
			"T3 finishes", "the computer is back 7s", "T3 answers slowly", "mention 1s", "restart 7s", "T3 finishes", "T3 is quick again"}},
		"a Stop beside a mention missed a run T3 had yet to begin": {false, []string{"T3 starts late", "press 5ms", "stop", "restart", "press 10ms", "T3 answers slowly", "mention 1s", "stop"}},
		"a run waiting on its question ended as an earlier run on its thread": {true, []string{"press", "mention", "the computer goes away", "restart 90s", "T3 finishes", "the computer is back 5ms", "press 5ms",
			"T3 asks 1s", "restart 5ms", "someone answers in T3 5ms", "answer 7s", "T3 fails", "press 1s", "T3 asks", "someone answers in T3 7s", "T3 finishes 1s"}},
		"a Stop as the answer was on its way reached only a mention":                 {false, []string{"press 1s", "T3 asks 1s", "T3 finishes 1s", "T3 answers slowly", "answer 5ms", "mention 1s", "stop 1s", "restart 5ms", "T3 is quick again"}},
		"a restart forgot a Stop T3 Code had yet to take":                            {false, []string{"T3 starts late", "press 1s", "stop", "crash", "press 1s", "T3 answers slowly", "mention 1s", "stop 5ms", "restart"}},
		"a Stop that could not reach T3 stopped the run again once it was continued": {false, []string{"press 1s", "T3 quits", "stop 4s", "T3 finishes", "T3 is up again", "continue 40s"}},
		"a Continue once T3 was up let the turn stopped before it work on":           {true, []string{"press 1s", "T3 quits", "stop 4s", "T3 is up again", "continue 60s"}},
		"a Continue while T3 was down let the turn stopped before it work on":        {true, []string{"press 1s", "T3 quits", "stop 4s", "continue 20s", "T3 is up again 60s"}},
		"a Continue before T3 began the turn stopped before it let that one work on": {true, []string{"T3 starts late", "press 1s", "stop 1s", "continue 60s"}},
		"a restart after a Continue let the turn stopped before it work on":          {true, []string{"T3 starts late", "press 5ms", "stop", "restart 1s", "T3 is quick again", "continue", "restart 7s"}},
		"a restart after a failed Continue let the turn stopped before it work on":   {false, []string{"press 1s", "T3 quits", "stop 1s", "continue 1s", "restart 1s", "T3 is up again 60s"}},
		"a Stop tried again stopped the mention that came after it":                  {false, []string{"press 1s", "mention 1s", "T3 quits", "T3 finishes 2s", "T3 is up again 1s", "stop 3s", "mention 10s"}},
		"a Stop as one of two turns ended stopped the mention that came after it":    {false, []string{"press 1s", "mention 1s", "T3 finishes", "stop 1s", "mention 20s"}},
		"a kill forgot the Stop of a run that waited for an answer":                  {false, []string{"press 1s", "T3 asks 1s", "Nexul is killed as Stop is pressed"}},
		"an answer T3 already had ended the run as done":                             {false, []string{"press 1s", "T3 asks 1s", "restart 1s", "someone answers in T3", "answer 1s", "T3 fails"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := make([]endStep, len(tt.steps))
			for i, s := range tt.steps {
				steps[i] = sceneStep(s, nil)
			}
			for range 10 {
				require.Empty(t, tellStory(t, tt.app, steps))
			}
		})
	}
}
