package t3clientv2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// source is one subscription's items; *t3rpc.Stream is the real one.
type source interface {
	Next(ctx context.Context) ([]json.RawMessage, error)
	Close()
}

const (
	// noteEvery repeats the standing note, which keeps the callers' silence windows open while the turn waits on T3.
	noteEvery = 5 * time.Minute
	// handoffCap is how long a turn whose run is done, or cut by a T3 restart, waits on handed-off work that sends no news.
	handoffCap = 60 * time.Minute
	// restartWait is how long a turn a T3 restart cut waits for the run T3 continues it in, which T3 starts as it boots.
	restartWait = 2 * time.Minute
	// updatedNote ends a turn whose resubscribe finds T3 Code on another protocol.
	updatedNote = "T3 Code was updated during this turn; ask again"
)

// resubscribeBackoff is the wait before each resubscribe in a row; the last wait repeats until resubscribeFor is up.
var resubscribeBackoff = []time.Duration{time.Second, 5 * time.Second, 25 * time.Second}

// resubscribeFor is how long resubscribes in a row go on before the turn ends, a play's silence window (ADR 0114).
const resubscribeFor = 15 * time.Minute

// resubscribeGrace is how long a stream stays up before its end no longer counts toward the resubscribes in a row.
const resubscribeGrace = time.Minute

// pump feeds a turn's stream through its watch until the watch ends the turn, resubscribing when the stream ends.
type pump struct {
	w    *watch
	open func(ctx context.Context, after int64) (source, error)
	// openChild subscribes to a handed-off agent's own thread, from a snapshot when after is 0.
	openChild func(ctx context.Context, threadID string, after int64) (source, error)
	decline   func(ctx context.Context, requestID string) error
	log       *slog.Logger
	live      *runningTurn
	// failures counts resubscribes since the stream last delivered anything or stayed up past resubscribeGrace.
	failures int
	// lostAt is when the resubscribes in a row began.
	lostAt time.Time
	// queued is whether the turn last reported waiting in T3's queue.
	queued bool
	// note is the standing note last shown, due when it is shown again.
	note string
	due  time.Time
	// capAt is when the turn stops waiting for handed-off work, zero until its own run is done or cut; seen is newest then.
	capAt time.Time
	seen  int64
	pills pills
	// feeds are the hand-offs' own threads by subagent id, each read into inbox by its own goroutine; nil once ended.
	feeds   map[string]source
	inbox   inbox
	reading sync.WaitGroup
}

func (p *pump) run(ctx context.Context, src source, out chan<- harness.Update) {
	defer close(out)
	ctx, cancel := context.WithCancel(ctx)
	defer p.unfollow(cancel)
	for src != nil {
		opened := time.Now()
		done, err := p.drain(ctx, src, out)
		src.Close()
		if done {
			return
		}
		if time.Since(opened) >= resubscribeGrace {
			p.failures = 0
		}
		p.log.Warn("t3clientv2: thread stream ended mid-turn", "after_sequence", p.w.cursor, "error", err)
		src = p.resubscribe(ctx, err, out)
		// The cap counts from the new stream, so a T3 restart longer than restartWait still gets to resume the turn.
		p.capAt = time.Time{}
	}
}

// drain reads src until the turn is over (true) or the stream ends (its error).
func (p *pump) drain(ctx context.Context, src source, out chan<- harness.Update) (bool, error) {
	for {
		if p.capped(ctx, out) || !p.remind(ctx, out) || !p.hear(ctx, out) {
			return true, nil
		}
		values, err := p.next(p.live.halted, src)
		if ctx.Err() != nil || p.stopped(ctx, out) {
			return true, nil
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			continue
		}
		if err != nil {
			return false, err
		}
		p.failures = 0
		if p.fold(ctx, values, out) {
			return true, nil
		}
	}
}

// next waits for the stream's next items, until the standing note is due, the cap, or news from a hand-off's thread.
func (p *pump) next(ctx context.Context, src source) ([]json.RawMessage, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !p.inbox.wait(cancel) {
		return nil, context.Canceled
	}
	deadline := p.due
	if !p.capAt.IsZero() && (deadline.IsZero() || p.capAt.Before(deadline)) {
		deadline = p.capAt
	}
	if deadline.IsZero() {
		return src.Next(ctx)
	}
	waitCtx, stop := context.WithDeadline(ctx, deadline)
	defer stop()
	return src.Next(waitCtx)
}

// fold applies items to the watch and forwards what it emits; true once the turn is over.
func (p *pump) fold(ctx context.Context, values []json.RawMessage, out chan<- harness.Update) bool {
	for _, raw := range values {
		updates, end := p.w.apply(decodeItem(p.log, raw))
		p.declineApprovals(ctx)
		for _, u := range updates {
			if !send(ctx, out, u) {
				return true
			}
		}
		if end != nil {
			p.finish(ctx, out, end)
			return true
		}
	}
	work := p.w.handoffs()
	p.pills.rows(work.subagents)
	p.follow(ctx)
	p.live.publish(work)
	return !p.hear(ctx, out)
}

// finish ends the turn with end, after its hand-offs' last state and the notes of what Stop could not stop.
func (p *pump) finish(ctx context.Context, out chan<- harness.Update, end *harness.TurnResult) {
	p.pills.rows(p.w.handoffs().subagents)
	state := harness.HandoffLeftRunning
	if p.live.halted.Err() != nil {
		state = harness.HandoffInterrupted
	}
	for _, u := range append(p.heard(), p.pills.end(state)...) {
		if !send(ctx, out, u) {
			return
		}
	}
	for _, summary := range p.live.takeNotes() {
		if !send(ctx, out, note(summary)) {
			return
		}
	}
	// A steered message's queued run is cancelled, and the run it joined replies to it.
	if p.live.steered.Load() && end.State == harness.TurnInterrupted {
		end = &harness.TurnResult{State: harness.TurnDone, Marker: end.Marker}
	}
	send(ctx, out, harness.Update{Terminal: end})
}

// declineApprovals refuses the approvals the watch just raised before they are forwarded, as protocol 1's client does.
func (p *pump) declineApprovals(ctx context.Context) {
	for _, id := range p.w.declines {
		if err := p.decline(ctx, id); err != nil {
			p.log.Warn("t3clientv2: auto-decline failed", "request", id, "error", err)
		}
	}
	p.w.declines = nil
}

// remind reports the turn entering or leaving T3's queue, and shows the standing note when it changes and again every noteEvery while it stands; false once ctx ends.
func (p *pump) remind(ctx context.Context, out chan<- harness.Update) bool {
	if queued := p.w.queued(); queued != p.queued {
		p.queued = queued
		if !send(ctx, out, harness.Update{Queued: &queued}) {
			return false
		}
	}
	note := p.w.standingNote()
	if note == nil {
		p.note, p.due = "", time.Time{}
		return true
	}
	now := time.Now()
	if note.Summary == p.note && now.Before(p.due) {
		return true
	}
	p.note, p.due = note.Summary, now.Add(noteEvery)
	note.At = now.UTC()
	return send(ctx, out, harness.Update{Activity: note})
}

// capped ends the turn done once handoffCap passes with no news from the work it handed off after its own run was
// done or cut; true once it did.
func (p *pump) capped(ctx context.Context, out chan<- harness.Update) bool {
	if !p.w.waiting() {
		return false
	}
	if seen := p.newest(); p.capAt.IsZero() || seen != p.seen {
		p.capAt, p.seen = time.Now().Add(p.wait()), seen
	}
	if time.Now().Before(p.capAt) {
		return false
	}
	if p.unresumed() {
		p.finish(ctx, out, p.w.stop())
		return true
	}
	p.finish(ctx, out, p.w.leave())
	return true
}

// unresumed is a turn a T3 restart cut that only waits for T3 to continue it.
func (p *pump) unresumed() bool {
	return p.w.resuming() && !p.w.pending()
}

// wait is how long the turn waits for news before the cap ends it.
func (p *pump) wait() time.Duration {
	if p.unresumed() {
		return restartWait
	}
	return handoffCap
}

// newest moves whenever the turn's thread or a hand-off's thread sends news; a resent snapshot leaves it.
func (p *pump) newest() int64 {
	sum := p.w.cursor
	for _, c := range p.pills.order {
		sum += c.cursor
	}
	return sum
}

// stopped ends the turn interrupted once Stop halted it.
func (p *pump) stopped(ctx context.Context, out chan<- harness.Update) bool {
	if p.live.halted.Err() == nil {
		return false
	}
	p.finish(ctx, out, p.w.stop())
	return true
}

// resubscribe opens the stream again after the cursor, ending the turn when it cannot or once Stop halted it.
func (p *pump) resubscribe(ctx context.Context, cause error, out chan<- harness.Update) source {
	if p.failures == 0 {
		p.lostAt = time.Now()
	}
	for time.Since(p.lostAt) < resubscribeFor {
		// halted ends with ctx too.
		select {
		case <-p.live.halted.Done():
		case <-time.After(resubscribeBackoff[min(p.failures, len(resubscribeBackoff)-1)]):
		}
		if ctx.Err() != nil || p.stopped(ctx, out) {
			return nil
		}
		p.failures++
		src, err := p.open(ctx, p.w.cursor)
		if errors.Is(err, harness.ErrProtocol) {
			p.finish(ctx, out, &harness.TurnResult{State: harness.TurnError, LastError: updatedNote})
			return nil
		}
		if err == nil {
			p.refollow()
			return src
		}
		p.log.Warn("t3clientv2: resubscribe failed", "attempt", p.failures, "error", err)
		cause = err
	}
	p.finish(ctx, out, &harness.TurnResult{State: harness.TurnError, LastError: fmt.Sprintf(
		"Lost the connection to T3 Code and couldn't resume the turn after %d tries: %v", p.failures, cause)})
	return nil
}

// follow subscribes to each handed-off agent's own thread once T3 names it, on the turn's connection.
func (p *pump) follow(ctx context.Context) {
	if p.feeds == nil {
		p.feeds = map[string]source{}
	}
	for _, c := range p.pills.order {
		id := c.row.ID
		if _, tried := p.feeds[id]; tried || c.row.ChildThreadID == "" {
			continue
		}
		src, err := p.openChild(ctx, c.row.ChildThreadID, c.cursor)
		if err != nil {
			p.log.Warn("t3clientv2: could not follow a handed-off agent's thread", "thread", c.row.ChildThreadID, "error", err)
			p.feeds[id] = nil
			continue
		}
		p.feeds[id] = src
		p.reading.Go(func() {
			defer logging.Recover(p.log, "t3 read")
			p.read(ctx, id, src)
		})
	}
}

// read hands one handed-off agent's thread items to the pump until that subscription ends.
func (p *pump) read(ctx context.Context, id string, src source) {
	for {
		values, err := src.Next(ctx)
		if ctx.Err() != nil {
			return
		}
		p.inbox.put(childItems{id: id, src: src, values: values, err: err})
		if err != nil {
			return
		}
	}
}

// refollow drops every hand-off subscription, since they share the turn's connection; the next fold opens them again.
func (p *pump) refollow() {
	for id, src := range p.feeds {
		if src != nil {
			src.Close()
		}
		delete(p.feeds, id)
	}
}

// unfollow ends every hand-off subscription once the turn is over.
func (p *pump) unfollow(cancel context.CancelFunc) {
	cancel()
	p.reading.Wait()
	p.refollow()
}

// heard folds what the hand-offs' threads sent into their pills; it returns the notes they raised.
func (p *pump) heard() []harness.Update {
	var notes []harness.Update
	for _, c := range p.inbox.take() {
		if p.feeds[c.id] != c.src {
			continue // from a subscription refollow already replaced
		}
		if c.err != nil {
			p.log.Warn("t3clientv2: a handed-off agent's thread stream ended", "subagent", c.id, "error", c.err)
			c.src.Close()
			p.feeds[c.id] = nil
			continue
		}
		for _, raw := range c.values {
			notes = append(notes, p.pills.apply(c.id, decodeItem(p.log, raw))...)
		}
	}
	return notes
}

// hear forwards what the hand-offs' threads sent: their notes, then each pill that changed; false once ctx ended.
func (p *pump) hear(ctx context.Context, out chan<- harness.Update) bool {
	for _, u := range append(p.heard(), p.pills.changed()...) {
		if !send(ctx, out, u) {
			return false
		}
	}
	return true
}

// childItems is one read of a handed-off agent's thread, tagged with the subscription it came from.
type childItems struct {
	id     string
	src    source
	values []json.RawMessage
	err    error
}

// inbox is what the hand-offs' readers hand the pump; a put wakes the pump from its wait on the turn's own thread.
// ponytail: unbounded while the pump is busy; give each reader back-pressure if a child thread ever floods it.
type inbox struct {
	mu    sync.Mutex
	items []childItems
	wake  context.CancelFunc
}

func (b *inbox) put(c childItems) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = append(b.items, c)
	if b.wake != nil {
		b.wake()
	}
}

// wait arms wake for the pump's next read of its own thread; false when items already wait.
func (b *inbox) wait(wake context.CancelFunc) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) > 0 {
		return false
	}
	b.wake = wake
	return true
}

func (b *inbox) take() []childItems {
	b.mu.Lock()
	defer b.mu.Unlock()
	items := b.items
	b.items, b.wake = nil, nil
	return items
}

func send(ctx context.Context, out chan<- harness.Update, u harness.Update) bool {
	select {
	case out <- u:
		return true
	case <-ctx.Done():
		return false
	}
}
