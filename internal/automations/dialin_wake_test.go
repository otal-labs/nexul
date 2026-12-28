package automations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

// passStatements is what one delivery pass over an empty log runs: the automation, its cursor, the settled position, its replays
// and the log.
const passStatements = 5

// statements counts every read the delivery pass makes, one statement each.
type statements struct {
	mu sync.Mutex
	n  int
}

func (s *statements) add() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
}

func (s *statements) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// countingLog is an event log of heads alone, which no pass finds anything in. fails makes that many of its next reads fail.
type countingLog struct {
	*statements
	heads []LogHead
	added int
	fails int
	// during, when set, runs once inside the next pass, after it has read the log.
	during func()
}

// read counts one statement, and is an error while reads are to fail.
func (c *countingLog) read() error {
	c.add()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fails == 0 {
		return nil
	}
	c.fails--
	return errors.New("the disk is away")
}

func (c *countingLog) failing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fails > 0
}

func (c *countingLog) failNext(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fails = n
}

// append adds an event on topic, as a commit would before it wakes anyone.
func (c *countingLog) append(topic string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.added++
	c.heads = append(c.heads, LogHead{Cursor: Cursor{ID: fmt.Sprintf("ev-%d", c.added)}, Topic: topic})
}

func (c *countingLog) HeadsFrom(_ context.Context, id string, limit int) ([]LogHead, error) {
	if err := c.read(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	at := slices.IndexFunc(c.heads, func(h LogHead) bool { return h.ID == id })
	if at < 0 {
		return nil, nil
	}
	return slices.Clone(c.heads[at:min(at+limit, len(c.heads))]), nil
}

func (c *countingLog) After(context.Context, []string, Cursor, int) ([]LogEvent, error) {
	c.mu.Lock()
	during := c.during
	c.during = nil
	c.mu.Unlock()
	err := c.read()
	if during != nil {
		during()
	}
	return nil, err
}

func (c *countingLog) Replays(context.Context, string, int) ([]LogEvent, error) {
	return nil, c.read()
}

func (c *countingLog) Latest(context.Context) (Cursor, bool, error) {
	if err := c.read(); err != nil {
		return Cursor{}, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.heads) == 0 {
		return Cursor{}, false, nil
	}
	return c.heads[len(c.heads)-1].Cursor, true, nil
}

func (c *countingLog) Settled(context.Context, Cursor) (Cursor, bool, error) {
	return Cursor{}, false, c.read()
}

type countingCursors struct{ *statements }

func (c countingCursors) Get(context.Context, string) (Cursor, bool, error) {
	c.add()
	return Cursor{}, true, nil
}

func (c countingCursors) Set(context.Context, string, Cursor) error {
	c.add()
	return nil
}

func (c countingCursors) Move(context.Context, string, Cursor) error {
	c.add()
	return nil
}

type countingRepo struct {
	Repo
	*statements
}

func (r countingRepo) Get(ctx context.Context, id string) (*Automation, error) {
	r.add()
	return r.Repo.Get(ctx, id)
}

// deliverRig is one delivery loop per automation over a shared log, with the two broadcasts that wake them.
type deliverRig struct {
	*countingLog
	h                 *DialinHandler
	repo              *fakeRepo
	changed, appended wake.Broadcast
}

// newDeliverRig runs a delivery loop for each automation id in topics, which follows that one topic.
func newDeliverRig(t *testing.T, topics map[string]string) *deliverRig {
	t.Helper()
	st := &statements{}
	r := &deliverRig{countingLog: &countingLog{statements: st}, repo: newFakeRepo()}
	for id, topic := range topics {
		r.repo.rows[id] = &Automation{ID: id, Enabled: true, Subscriptions: []string{topic}}
	}
	r.append("ws.created")
	r.h = NewDialinHandler(nil, DialinConfig{
		Repo: countingRepo{r.repo, st}, Cursors: countingCursors{st}, EventLog: r.countingLog, Wake: r.changed.Next, Appended: r.appended.Next, Logger: testLogger(),
	})
	for id := range topics {
		r.connect(t, id)
	}
	synctest.Wait()
	return r
}

// connect runs a delivery loop for id and returns how to end it.
func (r *deliverRig) connect(t *testing.T, id string) context.CancelFunc {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go r.h.deliverLoop(ctx, &automationConn{id: id})
	return cancel
}

// costs is the statements do leads to, with no time passing.
func (r *deliverRig) costs(do func()) int {
	before := r.count()
	do()
	synctest.Wait()
	return r.count() - before
}

func (r *deliverRig) publish(topics ...string) func() {
	return func() {
		for _, topic := range topics {
			r.append(topic)
		}
		r.appended.Notify()
	}
}

// One read of the log's end tells every connection, so an event nobody follows costs the same however many are connected.
func TestDeliverLoop_AnEventWakesOnlyTheConnectionsThatFollowItsTopic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created", "a2": "ticket.created", "a3": "doc.updated"})

		assert.Equal(t, 1, r.costs(r.publish("chat.message.posted")), "nobody follows it")
		assert.Equal(t, 1+passStatements, r.costs(r.publish("doc.updated")), "one follows it")
		assert.Equal(t, 1+2*passStatements, r.costs(r.publish("chat.message.posted", "ticket.created", "ticket.created")), "two follow one of the commit's topics")
		assert.Equal(t, 3*passStatements, r.costs(r.changed.Notify), "a setting may change what any of them follows")
	})
}

// A pass may take as long as the runs it starts. An event added meanwhile, which another connection's look finds first, is
// read by the next pass.
func TestDeliverLoop_AnEventAddedWhileAPassGoesOnIsReadAfterIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created", "a2": "doc.updated"})
		goOn := make(chan struct{})
		r.mu.Lock()
		r.during = func() { <-goOn }
		r.mu.Unlock()

		require.Equal(t, 1+passStatements, r.costs(r.publish("ticket.created")), "it is still in its pass")
		require.Equal(t, 1, r.costs(r.publish("ticket.created")), "the other one looks")
		assert.Equal(t, passStatements, r.costs(func() { close(goOn) }))
	})
}

// afterHeads runs then once, after the end of the log was read and before the reader hears of it.
type afterHeads struct {
	*countingLog
	then func()
}

func (l *afterHeads) HeadsFrom(ctx context.Context, id string, limit int) ([]LogHead, error) {
	heads, err := l.countingLog.HeadsFrom(ctx, id, limit)
	if then := l.then; then != nil {
		l.then = nil
		then()
	}
	return heads, err
}

func TestDeliverLoop_AnEventAddedJustAfterALookIsFoundByTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		r.h.tail.log = &afterHeads{countingLog: r.countingLog, then: r.publish("ticket.created")}

		assert.Equal(t, 2+passStatements, r.costs(r.publish("doc.updated")))
	})
}

func TestDeliverLoop_AChangeDuringAPassIsReadAfterIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		r.mu.Lock()
		r.during = r.changed.Notify
		r.mu.Unlock()

		assert.Equal(t, 1+2*passStatements, r.costs(r.publish("ticket.created")))
	})
}

// A connection that was replaced still follows the old topics, so what it read says nothing about its automation's new ones.
func TestLogTail_AReplacedConnectionMayNotSayHowFarItsAutomationRead(t *testing.T) {
	log := &countingLog{statements: &statements{}}
	log.append("ws.created")
	tail := newLogTail(log, func() <-chan struct{} { return nil })
	replaced, newest, next := &automationConn{id: "a1"}, &automationConn{id: "a1"}, &automationConn{id: "a1"}
	tail.follow(replaced)
	tail.join(t.Context(), replaced)
	tail.listens(replaced, []string{"ticket.created"})
	tail.passing(replaced)
	tail.follow(newest) // it follows doc.updated too, and goes before it read anything
	log.append("doc.updated")

	require.False(t, tail.due(t.Context(), replaced))
	assert.Zero(t, tail.follow(next))
}

// failingRepo fails one read of an automation's record, the nth.
type failingRepo struct {
	Repo
	n int
}

func (r *failingRepo) Get(ctx context.Context, id string) (*Automation, error) {
	if r.n--; r.n == 0 {
		return nil, errors.New("the disk is away")
	}
	return r.Repo.Get(ctx, id)
}

// A record that can't be read between two events says nothing about whether its automation still runs.
func TestDeliverLoop_ARecordThatCannotBeReadMidBatchIsNotTheEndOfIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log pagedLog
		for i := range 3 {
			log.events = append(log.events, LogEvent{ID: fmt.Sprintf("ev-%d", i+1), Topic: "ticket.created", Payload: []byte(`{"members_only":true}`), CreatedAt: time.Now()})
		}
		cursors := &memCursors{m: map[string]Cursor{}}
		repo := newFakeRepo()
		repo.rows["a1"] = &Automation{ID: "a1", Enabled: true, Subscriptions: []string{"ticket.created"}}
		// The pass reads it first, and then before each event.
		h := NewDialinHandler(nil, DialinConfig{Repo: &failingRepo{Repo: repo, n: 3}, Cursors: cursors, EventLog: log, Logger: testLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go h.deliverLoop(ctx, &automationConn{id: "a1"})
		synctest.Wait()
		stopped, _, err := cursors.Get(ctx, "a1")
		require.NoError(t, err)
		require.Equal(t, "ev-1", stopped.ID)

		time.Sleep(2 * time.Second)
		synctest.Wait()

		cur, _, err := cursors.Get(ctx, "a1")
		require.NoError(t, err)
		assert.Equal(t, "ev-3", cur.ID)
	})
}

// A look that failed has told nobody anything, so the next one, whoever makes it, starts where it did.
func TestDeliverLoop_ALookThatFailedLeavesItsEventsToTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created", "a2": "doc.updated"})
		goOn := make(chan struct{})
		r.mu.Lock()
		r.during = func() { <-goOn }
		r.mu.Unlock()
		require.Equal(t, 1+passStatements, r.costs(r.publish("doc.updated")), "a2 is still in its pass")
		r.failNext(1)
		require.Equal(t, 1+passStatements, r.costs(r.publish("doc.updated")), "a1 can't tell, so it reads for itself")

		assert.Equal(t, 1+passStatements, r.costs(func() { close(goOn) }))
	})
}

func TestDeliverLoop_AFollowedTopicPastOneReadOfTheLogsEndIsStillFound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		topics := append(slices.Repeat([]string{"chat.message.posted"}, 2*tailBatch), "ticket.created")

		assert.Equal(t, 3+passStatements, r.costs(r.publish(topics...)))
	})
}

// What an automation follows is read before the log each pass, so a topic it was given is waited for from then on.
func TestDeliverLoop_AnAutomationGivenATopicOrConnectedLaterHearsItsNextEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		require.Equal(t, 1, r.costs(r.publish("doc.updated")))

		r.repo.mu.Lock()
		r.repo.rows["a1"] = &Automation{ID: "a1", Enabled: true, Subscriptions: []string{"ticket.created", "doc.updated"}}
		r.repo.rows["a2"] = &Automation{ID: "a2", Enabled: true, Subscriptions: []string{"doc.updated"}}
		r.repo.mu.Unlock()
		require.Equal(t, passStatements, r.costs(r.changed.Notify))
		require.Equal(t, passStatements, r.costs(func() { r.connect(t, "a2") }), "it reads what it missed by itself")

		assert.Equal(t, 1+2*passStatements, r.costs(r.publish("doc.updated")))
	})
}

// The clean-up may delete the event the shared read stands on, and nobody keeps its place while no automation is connected.
func TestDeliverLoop_APlaceInTheLogThatIsGoneHasEveryoneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created", "a2": "doc.updated"})
		r.mu.Lock()
		r.heads = nil
		r.mu.Unlock()

		assert.Equal(t, 2+2*passStatements, r.costs(r.publish("chat.message.posted")), "the look that finds it gone, a new place, and a pass each")
		assert.Equal(t, 1, r.costs(r.publish("chat.message.posted")), "and it follows on from there")
	})
}

func TestDeliverLoop_WithNobodyConnectedAnEventCostsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, nil)
		leave := r.connect(t, "gone")
		synctest.Wait()
		leave()
		synctest.Wait()

		assert.Zero(t, r.costs(r.publish("ticket.created")))
	})
}

// Nothing else may come to bring a failed read back, so it is made again by itself, long before the fallback.
func TestDeliverLoop_AFailedReadIsMadeAgainByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		r.failNext(3) // the end of the log, and the first read of two passes

		require.Positive(t, r.costs(r.publish("ticket.created")))
		began := time.Now()
		for r.failing() {
			time.Sleep(100 * time.Millisecond)
			synctest.Wait()
		}
		assert.Positive(t, r.costs(func() { time.Sleep(3 * time.Second) }), "the pass that works")
		assert.Less(t, time.Since(began), 10*time.Second)
		assert.Zero(t, r.costs(func() { time.Sleep(time.Minute) }), "and no more after it")
	})
}

// Events keep having the pass made again while the database is away. They must not push its own retry further out, or the
// last of them would wait for minutes once it is back.
func TestDeliverLoop_AfterAnOutageOnABusyLogItCatchesUpSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		r.failNext(1000)
		for range 60 {
			r.publish("ticket.created")()
			time.Sleep(time.Second)
		}
		r.failNext(0)
		synctest.Wait()

		assert.Equal(t, passStatements, r.costs(func() { time.Sleep(time.Minute) }), "one pass, no later than the outage was long")
	})
}

// A database that stays away is not asked every second for ever.
func TestDeliverLoop_AReadThatKeepsFailingIsMadeLessAndLess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDeliverRig(t, map[string]string{"a1": "ticket.created"})
		r.failNext(1000)

		assert.LessOrEqual(t, r.costs(func() { r.publish("ticket.created")(); time.Sleep(time.Hour) }), 100)
	})
}

func TestDeliverLoop_TenIdleMinutesRunAHandfulOfStatements(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newDeliverRig(t, map[string]string{"a1": "ticket.created"})

		time.Sleep(10 * time.Minute)
		synctest.Wait()

		assert.Greater(t, st.count(), passStatements, "the safety net still reads an idle connection")
		assert.LessOrEqual(t, st.count(), 1+3*passStatements, "an idle connection runs a pass at connect and every few minutes, not every few seconds")
	})
}

// pagedLog answers After from a fixed log by cursor and limit, as the outbox query does.
type pagedLog struct{ events []LogEvent }

func (l pagedLog) After(_ context.Context, _ []string, c Cursor, limit int) ([]LogEvent, error) {
	var out []LogEvent
	for _, ev := range l.events {
		if ev.ID > c.ID && len(out) < limit {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (pagedLog) HeadsFrom(context.Context, string, int) ([]LogHead, error) { return nil, nil }

func (pagedLog) Replays(context.Context, string, int) ([]LogEvent, error) { return nil, nil }

func (pagedLog) Latest(context.Context) (Cursor, bool, error) { return Cursor{}, false, nil }
func (pagedLog) Settled(context.Context, Cursor) (Cursor, bool, error) {
	return Cursor{}, false, nil
}

type memCursors struct {
	mu sync.Mutex
	m  map[string]Cursor
}

func (c *memCursors) Get(_ context.Context, id string) (Cursor, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.m[id]
	return cur, ok, nil
}

func (c *memCursors) Move(ctx context.Context, id string, cur Cursor) error {
	return c.Set(ctx, id, cur)
}

func (c *memCursors) Set(_ context.Context, id string, cur Cursor) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[id] = cur
	return nil
}

func TestDeliverLoop_ABacklogPastOneBatchDrainsWithoutACommitOrTheFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.Now()
		var log pagedLog
		for i := range 125 {
			log.events = append(log.events, LogEvent{ID: fmt.Sprintf("ev-%03d", i+1), Topic: "ticket.created", Payload: []byte(`{"members_only":true}`), CreatedAt: at})
		}
		cursors := &memCursors{m: map[string]Cursor{}}
		repo := newFakeRepo()
		repo.rows["a1"] = &Automation{ID: "a1", Enabled: true, Subscriptions: []string{"ticket.created"}}
		var commits wake.Broadcast
		h := NewDialinHandler(nil, DialinConfig{Repo: repo, Cursors: cursors, EventLog: log, BatchSize: 50, Wake: commits.Next, Logger: testLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)

		go h.deliverLoop(ctx, &automationConn{id: "a1"})
		synctest.Wait()

		cur, _, err := cursors.Get(ctx, "a1")
		require.NoError(t, err)
		assert.Equal(t, "ev-125", cur.ID, "three batches go through at once, with no commit and no time passing")
	})
}
