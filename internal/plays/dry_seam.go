package plays

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// HarnessPreviewer says where a queued run would land now from what Nexul last heard, asking no computer and saving
// nothing; a dry run reads it in place of the resolver (ADR 0252).
type HarnessPreviewer interface {
	PreviewQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error)
}

// dryRecord holds what a dry run's runner would have written, started or sent; nothing in it leaves the process.
type dryRecord struct {
	mu sync.Mutex
	// writes names each write held back, in order.
	writes []string
	// items are those the queue took, in order.
	items []*QueueItem
	// started counts runs the dry run moved to started, which the month's count reads on top of the store's; starts
	// keeps them for the locks they hold.
	started int
	starts  []QueueItem
	// onComputer counts the runs this dry run started per computer, and running the store's, read once.
	onComputer map[string]int
	running    map[string]int
	// full names the computer the last launch found full with this dry run's own starts.
	full     string
	breakers map[string]*Breaker
	trail    *Trail
	choice   HarnessChoice
	turns    chan agent.TurnRequest
}

func newDryRecord() *dryRecord {
	return &dryRecord{breakers: map[string]*Breaker{}, onComputer: map[string]int{}, turns: make(chan agent.TurnRequest, 1)}
}

func (d *dryRecord) wrote(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.writes = append(d.writes, name)
}

// dry is r with every port that writes, sends or starts something swapped for one that records it in rec (ADR 0252):
// the dry run then walks the real matcher, queue and launch, and only the ports differ. Ports that only read are shared.
func (r *Runner) dry(rec *dryRecord, tested *AutoPlay) *Runner {
	d := &Runner{
		plays: dryPlays{Repo: r.plays, tested: tested}, trails: dryTrails{TrailRepo: r.trails, rec: rec}, queue: dryQueue{QueueRepo: r.queue, rec: rec},
		asks:    r.asks,
		harness: dryHarness{real: r.harness, rec: rec}, threads: dryThreads{rec: rec}, turns: dryTurns{rec: rec},
		perm: r.perm, targets: r.targets, projects: r.projects, memories: r.memories, users: r.users,
		checkouts: r.checkouts, facts: r.facts, pulls: r.pulls, stacks: r.stacks, background: r.background,
		log: r.log, now: r.now, silence: r.silence, kick: make(chan struct{}, 1), scheduleKick: make(chan struct{}, 1),
		runs: map[string]*trailObserver{},
	}
	if r.links != nil {
		d.links = dryLinks{r.links}
	}
	return d
}

// dryPlays reads the store, except the auto play under test, which it answers as switched on, saved or not.
type dryPlays struct {
	Repo
	tested *AutoPlay
}

func (p dryPlays) GetAutoPlay(ctx context.Context, id string) (*AutoPlay, error) {
	if id == p.tested.ID {
		a := *p.tested
		return &a, nil
	}
	return p.Repo.GetAutoPlay(ctx, id)
}

func (dryPlays) Create(context.Context, *Play, Revision, ...eventbus.OutboxEvent) error {
	return dryRefused()
}
func (dryPlays) Update(context.Context, *Play, Revision, ...eventbus.OutboxEvent) error {
	return dryRefused()
}
func (dryPlays) Delete(context.Context, string, ...eventbus.OutboxEvent) error { return dryRefused() }
func (dryPlays) CreateAutoPlay(context.Context, *AutoPlay, ...eventbus.OutboxEvent) error {
	return dryRefused()
}

func (dryPlays) UpdateAutoPlay(context.Context, *AutoPlay, ...eventbus.OutboxEvent) error {
	return dryRefused()
}
func (dryPlays) DeleteAutoPlay(context.Context, string, ...eventbus.OutboxEvent) error {
	return dryRefused()
}

// dryRefused fails a write no step of a dry run makes, so a later change that adds one fails loudly instead of saving.
func dryRefused() error {
	return fmt.Errorf("%w: a dry run saves nothing", apperrs.ErrConflict)
}

// dryQueue records the queue's writes and answers the reads a later step makes as if they had been saved.
type dryQueue struct {
	QueueRepo
	rec *dryRecord
}

// EnqueueRun answers as the store does: nothing goes in while the same auto play already waits on the target.
func (q dryQueue) EnqueueRun(ctx context.Context, it *QueueItem, _ ...eventbus.OutboxEvent) (bool, error) {
	q.rec.wrote("EnqueueRun")
	waiting, err := q.ListQueuedByTargets(ctx, it.TargetType, []string{it.TargetID})
	if err != nil {
		return false, err
	}
	if it.Status == QueueQueued && slices.ContainsFunc(waiting, func(w *QueueItem) bool { return w.AutoPlayID == it.AutoPlayID }) {
		return false, nil
	}
	q.rec.mu.Lock()
	defer q.rec.mu.Unlock()
	q.rec.items = append(q.rec.items, it)
	return true, nil
}

// EnqueueAssigned writes nothing: a dry run tests an auto play, and assigning is a person's, never one of its steps.
func (q dryQueue) EnqueueAssigned(context.Context, *QueueItem, ...eventbus.OutboxEvent) (bool, error) {
	q.rec.wrote("EnqueueAssigned")
	return false, nil
}

func (q dryQueue) MoveQueueItem(_ context.Context, it *QueueItem, _ QueueStatus, _ ...eventbus.OutboxEvent) error {
	q.rec.wrote("MoveQueueItem")
	if it.Status == QueueStarted {
		q.rec.mu.Lock()
		q.rec.started++
		q.rec.starts = append(q.rec.starts, *it)
		q.rec.mu.Unlock()
	}
	return nil
}

// LockHeld adds the locks of the runs this dry run started, so a second match behind one at a time waits as it would.
func (q dryQueue) LockHeld(ctx context.Context, lockKey, exceptID string) (bool, error) {
	q.rec.mu.Lock()
	held := slices.ContainsFunc(q.rec.starts, func(s QueueItem) bool { return s.LockKey == lockKey && s.ID != exceptID })
	q.rec.mu.Unlock()
	if held {
		return true, nil
	}
	return q.QueueRepo.LockHeld(ctx, lockKey, exceptID)
}

func (q dryQueue) RepointQueueItem(context.Context, *QueueItem, ...eventbus.OutboxEvent) error {
	q.rec.wrote("RepointQueueItem")
	return nil
}

func (q dryQueue) WakePerson(context.Context, string, time.Time) error {
	q.rec.wrote("WakePerson")
	return nil
}

func (q dryQueue) WakePlay(context.Context, string, time.Time) error {
	q.rec.wrote("WakePlay")
	return nil
}

func (q dryQueue) RecoverDispatching(context.Context) error {
	q.rec.wrote("RecoverDispatching")
	return nil
}

func (q dryQueue) CreateSweep(context.Context, *Sweep, ...eventbus.OutboxEvent) (bool, error) {
	q.rec.wrote("CreateSweep")
	return true, nil
}

func (q dryQueue) FinishSweep(context.Context, *Sweep, ...eventbus.OutboxEvent) (bool, error) {
	q.rec.wrote("FinishSweep")
	return true, nil
}

func (q dryQueue) SetRunCaps(context.Context, RunCaps, time.Time, ...eventbus.OutboxEvent) error {
	q.rec.wrote("SetRunCaps")
	return nil
}

func (q dryQueue) NoteCapCrossed(context.Context, string, int, time.Time, eventbus.OutboxEvent) error {
	q.rec.wrote("NoteCapCrossed")
	return nil
}

func (q dryQueue) SaveBreaker(_ context.Context, b *Breaker, _ ...eventbus.OutboxEvent) error {
	q.rec.wrote("SaveBreaker")
	q.rec.mu.Lock()
	defer q.rec.mu.Unlock()
	saved := *b
	q.rec.breakers[breakerKey(b.PlayID, b.TargetType, b.TargetID)] = &saved
	return nil
}

// CountStarted adds the runs this dry run started, so a cap it would reach part way through says so for the rest.
func (q dryQueue) CountStarted(ctx context.Context, workspaceID string, since time.Time) (int, error) {
	n, err := q.QueueRepo.CountStarted(ctx, workspaceID, since)
	q.rec.mu.Lock()
	defer q.rec.mu.Unlock()
	return n + q.rec.started, err
}

func (q dryQueue) GetBreaker(ctx context.Context, playID string, targetType TargetType, targetID string) (*Breaker, error) {
	q.rec.mu.Lock()
	b, ok := q.rec.breakers[breakerKey(playID, targetType, targetID)]
	q.rec.mu.Unlock()
	if ok {
		return b, nil
	}
	return q.QueueRepo.GetBreaker(ctx, playID, targetType, targetID)
}

func breakerKey(playID string, targetType TargetType, targetID string) string {
	return playID + ":" + targetKey(targetType, targetID)
}

// dryTrails records a trail the run would have written; reads go to the store.
type dryTrails struct {
	TrailRepo
	rec *dryRecord
}

// CreateTrail refuses a launch its computer has no room for, counting this dry run's own starts as the store's insert
// counts saved ones, so a second match on a full computer waits as it would.
func (t dryTrails) CreateTrail(ctx context.Context, trail *Trail, _ ...eventbus.OutboxEvent) error {
	t.rec.wrote("CreateTrail")
	full, err := t.full(ctx, trail)
	if err != nil || full {
		return err
	}
	t.rec.mu.Lock()
	defer t.rec.mu.Unlock()
	if trail.State == TrailStarting {
		t.rec.onComputer[trail.ComputerID]++
	}
	saved := *trail
	t.rec.trail = &saved
	return nil
}

// full is whether a starting trail held to RoomFor finds its computer full; shortcut: the store's count here leaves out
// runs waiting on a question, which the real insert counts, until a dry run needs to say so.
func (t dryTrails) full(ctx context.Context, trail *Trail) (bool, error) {
	if trail.RoomFor <= 0 || trail.State != TrailStarting {
		return false, nil
	}
	t.rec.mu.Lock()
	running := t.rec.running
	t.rec.mu.Unlock()
	if running == nil {
		list, err := t.ListRunningTrails(ctx)
		if err != nil {
			return false, err
		}
		running = map[string]int{}
		for _, tr := range list {
			running[tr.ComputerID]++
		}
	}
	t.rec.mu.Lock()
	defer t.rec.mu.Unlock()
	t.rec.running = running
	if running[trail.ComputerID]+t.rec.onComputer[trail.ComputerID] < trail.RoomFor {
		return false, nil
	}
	t.rec.full = trail.ComputerID
	return true, fmt.Errorf("insert trail %s: %w", trail.ID, ErrComputerFull)
}

func (t dryTrails) UpdateTrail(context.Context, *Trail, ...eventbus.OutboxEvent) error {
	t.rec.wrote("UpdateTrail")
	return nil
}

func (t dryTrails) ClaimTrail(context.Context, string, TrailState, TrailState) (bool, error) {
	t.rec.wrote("ClaimTrail")
	return true, nil
}

// ListAnsweredWaiting is empty, so a dry run lets no real run go on.
func (t dryTrails) ListAnsweredWaiting(context.Context) ([]*Trail, error) { return nil, nil }

func (t dryTrails) MarkQuestionReminded(context.Context, string, time.Time, time.Time, eventbus.OutboxEvent) (bool, error) {
	t.rec.wrote("MarkQuestionReminded")
	return false, nil
}

func (t dryTrails) RecordMemoryRead(context.Context, string, string, string, time.Time) error {
	t.rec.wrote("RecordMemoryRead")
	return nil
}

// errHeadsNotRead is a dry run declining to ask a git host for a pull request's head.
var errHeadsNotRead = errors.New("a dry run reads no pull request from its git host")

// dryLinks reads links from the store but asks no git host.
type dryLinks struct{ LinkReader }

func (dryLinks) PullRequestHeads(context.Context, string) ([]PullRequestHead, error) {
	return nil, errHeadsNotRead
}

func (dryLinks) HealHeads(context.Context, string) ([]PullRequestHead, error) {
	return nil, errHeadsNotRead
}

// dryHarness asks the previewer where the run would land instead of a computer; without one it says it cannot tell.
type dryHarness struct {
	real HarnessResolver
	rec  *dryRecord
}

func (h dryHarness) preview(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	p, ok := h.real.(HarnessPreviewer)
	if !ok {
		err := fmt.Errorf("%w: where it would run cannot be read here", apperrs.ErrConflict)
		return HarnessChoice{}, &HarnessRefusal{Reason: "no_computer_ready", Err: err}
	}
	got, err := p.PreviewQueuedTarget(ctx, userID, projectID, choice)
	if err == nil {
		h.rec.mu.Lock()
		h.rec.choice = got
		h.rec.mu.Unlock()
	}
	return got, err
}

func (h dryHarness) ResolveTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.preview(ctx, userID, projectID, choice)
}

func (h dryHarness) ResolveQueuedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.preview(ctx, userID, projectID, choice)
}

func (h dryHarness) ResolvePersonTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.preview(ctx, userID, projectID, choice)
}

func (h dryHarness) ResolveRecordedTarget(ctx context.Context, userID, projectID string, choice HarnessChoice) (HarnessChoice, error) {
	return h.preview(ctx, userID, projectID, choice)
}

// dryConversation stands in for the target's thread, which a dry run never opens.
const dryConversation = "dry-run"

// dryThreads opens no thread and posts nothing.
type dryThreads struct{ rec *dryRecord }

func (t dryThreads) GetOrCreateTicketThread(context.Context, string, string, string) (string, error) {
	t.rec.wrote("GetOrCreateTicketThread")
	return dryConversation, nil
}

func (t dryThreads) GetOrCreateDocThread(context.Context, string, string, string) (string, error) {
	t.rec.wrote("GetOrCreateDocThread")
	return dryConversation, nil
}

func (t dryThreads) GetOrCreateInterviewThread(context.Context, string, string, string) (string, error) {
	t.rec.wrote("GetOrCreateInterviewThread")
	return dryConversation, nil
}

func (t dryThreads) GetOrCreateStackThread(context.Context, string, string, string, string) (string, error) {
	t.rec.wrote("GetOrCreateStackThread")
	return dryConversation, nil
}

func (t dryThreads) PostMessage(context.Context, string, string, string) (string, error) {
	t.rec.wrote("PostMessage")
	return "", nil
}

func (t dryThreads) PostSteerMessage(context.Context, string, string, string) error {
	t.rec.wrote("PostSteerMessage")
	return nil
}

func (t dryThreads) PostSystemMessage(context.Context, string, string, string) error {
	t.rec.wrote("PostSystemMessage")
	return nil
}

// dryTurns keeps the turn a run would have started and ends it at once, so no agent is asked anything.
type dryTurns struct{ rec *dryRecord }

func (t dryTurns) RunTurn(_ context.Context, req agent.TurnRequest) {
	t.rec.wrote("RunTurn")
	// Ended before it is handed over, so whatever the run's end writes is recorded by the time the dry run reads it.
	if req.Observer != nil {
		req.Observer.OnFinished(harness.TurnResult{State: harness.TurnDone}, "")
	}
	select {
	case t.rec.turns <- req:
	default:
	}
}

func (dryTurns) Interrupt(context.Context, string) error { return nil }

func (dryTurns) TakeBack(context.Context, agent.TurnRequest) {}

func (dryTurns) Answer(context.Context, string, string, harness.QuestionAnswer) error {
	return apperrs.ErrNotFound
}
