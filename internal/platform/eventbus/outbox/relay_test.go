package outbox_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

var errPublish = errors.New("publish refused")

const fallbackInterval = 5 * time.Second

func insertRow(t *testing.T, db *sql.DB, id, topic string, published int, createdAt int64) {
	_, err := db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES (?, ?, ?, ?, ?)`,
		id, topic, []byte(`{}`), createdAt, published)
	require.NoError(t, err)
}

type fakePublisher struct {
	mu        sync.Mutex
	calls     []string
	ids       []string
	failCount atomic.Int32
}

func (f *fakePublisher) Publish(ctx context.Context, topic string, payload any) error {
	return f.publish("", topic)
}

func (f *fakePublisher) PublishWithID(ctx context.Context, id, topic string, payload any) error {
	return f.publish(id, topic)
}

func (f *fakePublisher) PublishTracked(ctx context.Context, id, topic string, payload any, settled func(error)) error {
	err := f.publish(id, topic)
	settled(err)
	return err
}

func (f *fakePublisher) publish(id, topic string) error {
	if f.failCount.Add(-1) >= 0 {
		return errPublish
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, topic)
	f.ids = append(f.ids, id)
	return nil
}

func (f *fakePublisher) topics() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	copy(out, f.calls)
	return out
}

func (f *fakePublisher) eventIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.ids))
	copy(out, f.ids)
	return out
}

func TestRelay_Run_PublishesAndMarks(t *testing.T) {
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	insertRow(t, db, "e1", "a.created", 0, 1000)
	insertRow(t, db, "e2", "b.created", 0, 2000)
	insertRow(t, db, "e3", "c.created", 1, 3000)

	pub := &fakePublisher{}
	relay := outbox.NewRelay(s.Outbox, pub, outbox.RelayConfig{Interval: 5 * time.Millisecond, BatchSize: 10, Logger: testutil.DiscardLogger()})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- relay.Run(ctx) }()

	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(1) FROM outbox WHERE published = 0`).Scan(&n))
		return n == 0
	}, 2*time.Second, 5*time.Millisecond)

	assert.ElementsMatch(t, []string{"a.created", "b.created"}, pub.topics())
	cancel()
	require.NoError(t, <-done)
}

func TestRelay_Run_RetriesAfterPublishFailure(t *testing.T) {
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	insertRow(t, db, "e1", "a.created", 0, 1000)

	pub := &fakePublisher{}
	pub.failCount.Store(1)
	relay := outbox.NewRelay(s.Outbox, pub, outbox.RelayConfig{Interval: 5 * time.Millisecond, BatchSize: 10, Logger: testutil.DiscardLogger()})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- relay.Run(ctx) }()

	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(1) FROM outbox WHERE published = 0`).Scan(&n))
		return n == 0
	}, 2*time.Second, 5*time.Millisecond)

	assert.Equal(t, []string{"a.created"}, pub.topics())
	cancel()
	require.NoError(t, <-done)
}

func TestRelay_Run_StopsOnContextCancel(t *testing.T) {
	db := migrated.DB(t)
	pub := &fakePublisher{}
	relay := outbox.NewRelay(storage.New(db, []byte("0123456789abcdef0123456789abcdef")).Outbox, pub, outbox.RelayConfig{Interval: time.Hour, Logger: testutil.DiscardLogger()})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- relay.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("relay did not stop on context cancel")
	}
}

// TestRelay_PublishWithID_UsesRowID is the ws-33 regression: the relay must
// publish each pending row under the row's own ID, so a crash-redelivered
// row keeps the same bus event ID as the first attempt and consumers can
// dedupe it.
func TestRelay_PublishWithID_UsesRowID(t *testing.T) {
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	insertRow(t, db, "row-1", "a.created", 0, 1000)
	insertRow(t, db, "row-2", "b.created", 0, 2000)

	pub := &fakePublisher{}
	relay := outbox.NewRelay(s.Outbox, pub, outbox.RelayConfig{Interval: 5 * time.Millisecond, BatchSize: 10, Logger: testutil.DiscardLogger()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context

	require.Eventually(t, func() bool {
		return len(pub.eventIDs()) == 2
	}, 2*time.Second, 5*time.Millisecond)
	assert.ElementsMatch(t, []string{"row-1", "row-2"}, pub.eventIDs())
}

// TestRelay_CrashRedelivery_DedupeEndToEnd covers the ws-33 AC end-to-end with
// the real bus: an outbox row is published under its row ID; after a simulated
// crash (row unmarked) the relay re-emits the same ID; a subscriber that
// already processed it skips, a subscriber that had not yet processed it runs.
func TestRelay_CrashRedelivery_DedupeEndToEnd(t *testing.T) {
	db := migrated.DB(t)
	st := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))

	bus := inprocess.New(inprocess.Options{
		Logger:      testutil.DiscardLogger(),
		DedupeStore: st.ProcessedEvents,
	})
	defer func() { require.NoError(t, bus.Close()) }()
	ctx := context.Background()

	var a, b atomic.Int32
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "consumer-a", "ticket.created", func(ctx context.Context, ev eventbus.Event) error {
		a.Add(1)
		return nil
	}))

	relay := outbox.NewRelay(st.Outbox, bus, outbox.RelayConfig{Interval: 5 * time.Millisecond, BatchSize: 10, Logger: testutil.DiscardLogger()})
	insertRow(t, db, "row-1", "ticket.created", 0, 1000)

	runCtx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan error, 1)
	go func() { done1 <- relay.Run(runCtx1) }()
	require.Eventually(t, func() bool { return a.Load() == 1 }, time.Second, 5*time.Millisecond)
	cancel1()
	require.NoError(t, <-done1)

	// Simulate a crash: the row was not marked published, so the relay
	// re-emits it on the next boot. consumer-b subscribes on this "restart".
	_, err := db.Exec(`UPDATE outbox SET published = 0 WHERE id = 'row-1'`)
	require.NoError(t, err)
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "consumer-b", "ticket.created", func(ctx context.Context, ev eventbus.Event) error {
		b.Add(1)
		return nil
	}))

	runCtx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- relay.Run(runCtx2) }()
	// Delivery and the mark finish in either order; cancelling before the mark fails it on a dead context.
	require.Eventually(t, func() bool { return b.Load() == 1 }, time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(1) FROM outbox WHERE id = 'row-1' AND published = 1`).Scan(&n))
		return n == 1
	}, time.Second, 5*time.Millisecond, "row must be marked published after the successful re-publish")
	cancel2()
	require.NoError(t, <-done2)

	assert.Equal(t, int32(1), a.Load(), "consumer that already processed the row must not process it again")
	assert.Equal(t, int32(1), b.Load(), "consumer that had not processed the row must process the redelivery")
}

type memStore struct {
	mu    sync.Mutex
	rows  []outbox.Entry
	reads int
	err   error
	// markFails is how many marks fail before they succeed.
	markFails int
	// duringRead runs once, after the first read, as a commit that lands while the relay flushes.
	duringRead func(*memStore)
}

func (m *memStore) Unpublished(_ context.Context, limit int) ([]outbox.Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	rows := slices.Clone(m.rows[:min(limit, len(m.rows))])
	if f := m.duringRead; f != nil {
		m.duringRead = nil
		f(m)
	}
	return rows, m.err
}

func (m *memStore) readCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads
}

func (m *memStore) MarkPublished(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.markFails > 0 {
		m.markFails--
		return errPublish
	}
	m.rows = slices.DeleteFunc(m.rows, func(e outbox.Entry) bool { return e.ID == id })
	return nil
}

// heldPublisher records each row it is handed and settles none, as a bus whose handlers are all still running.
type heldPublisher struct {
	mu  sync.Mutex
	ids []string
}

func (h *heldPublisher) PublishTracked(_ context.Context, id, _ string, _ any, _ func(error)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ids = append(h.ids, id)
	return nil
}

func (h *heldPublisher) handed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.ids)
}

// Rows whose handlers are still running never fill the read: a topic with slow handlers holds back none of the rows
// behind it, so another topic's row past one batch is still handed out (ADR 0227 saw a hundred stuck rows stop all).
func TestRelay_RowsStillInFlightLeaveTheReadToTheRowsBehindThem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{rows: []outbox.Entry{
			{ID: "deploy-1", Topic: "deploy.updated"}, {ID: "deploy-2", Topic: "deploy.updated"}, {ID: "other-1", Topic: "chat.message.created"},
		}}
		pub := &heldPublisher{}
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{BatchSize: 2, Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()
		require.Equal(t, []string{"deploy-1", "deploy-2"}, pub.handed())

		commits.Notify()
		synctest.Wait()

		assert.Equal(t, []string{"deploy-1", "deploy-2", "other-1"}, pub.handed(), "the next read reaches past the rows in flight")
	})
}

func TestRelay_Run_ACommitWakesItBeforeTheNextPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{}
		pub := &fakePublisher{}
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()

		store.mu.Lock()
		store.rows = append(store.rows, outbox.Entry{ID: "e1", Topic: "chat.message.created", Payload: []byte(`{}`)})
		store.mu.Unlock()
		commits.Notify()
		synctest.Wait()

		assert.Equal(t, []string{"chat.message.created"}, pub.topics(), "published with no time passing")
	})
}

// The relay takes the wake before it reads, so a row committed after the read is not left for some later commit.
func TestRelay_Run_ACommitDuringAFlushIsNotMissed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var commits wake.Broadcast
		store := &memStore{duringRead: func(m *memStore) {
			m.rows = append(m.rows, outbox.Entry{ID: "late", Topic: "chat.message.created", Payload: []byte(`{}`)})
			commits.Notify()
		}}
		pub := &fakePublisher{}
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()

		assert.Equal(t, []string{"chat.message.created"}, pub.topics(), "the row committed mid-flush goes out with no other commit")
	})
}

// NEXUL-504: an idle relay used to read the outbox every 5 seconds beside the commit wake.
func TestRelay_Run_AnIdleRelayReadsNothingUntilACommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{}
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, &fakePublisher{}, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()
		atStart := store.readCount()

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, atStart, store.readCount(), "no read in an idle hour")

		commits.Notify()
		synctest.Wait()
		assert.Equal(t, atStart+1, store.readCount(), "a commit reads once")
	})
}

// failingHandlers takes every publish and settles the first n with an error, as handlers that fail after the
// publish returned.
type failingHandlers struct {
	fakePublisher
	n atomic.Int32
}

func (f *failingHandlers) PublishTracked(_ context.Context, id, topic string, _ any, settled func(error)) error {
	if f.n.Add(-1) >= 0 {
		settled(errPublish)
		return nil
	}
	settled(f.publish(id, topic))
	return nil
}

func TestRelay_Run_ADeliveryWhoseHandlersFailIsReadAgainAfterTheInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{rows: []outbox.Entry{{ID: "e1", Topic: "chat.message.created", Payload: []byte(`{}`)}}}
		pub := &failingHandlers{}
		pub.n.Store(1)
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()
		require.Empty(t, pub.topics(), "the first delivery fails")

		time.Sleep(fallbackInterval - time.Nanosecond)
		synctest.Wait()
		require.Empty(t, pub.topics(), "nothing retries it before the interval")

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		assert.Equal(t, []string{"chat.message.created"}, pub.topics(), "the retry delivers it")
	})
}

func TestRelay_Run_AFailedPublishIsRetriedAtTheFallbackInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{rows: []outbox.Entry{{ID: "e1", Topic: "chat.message.created", Payload: []byte(`{}`)}}}
		pub := &fakePublisher{}
		pub.failCount.Store(1)
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()
		require.Empty(t, pub.topics(), "the first publish is refused")

		time.Sleep(fallbackInterval - time.Nanosecond)
		synctest.Wait()
		require.Empty(t, pub.topics(), "nothing retries it before the fallback interval")

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		assert.Equal(t, []string{"chat.message.created"}, pub.topics(), "the fallback poll retries it")
	})
}

func TestRelay_Run_AFailedMarkIsRetriedAtTheFallbackInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{rows: []outbox.Entry{{ID: "e1", Topic: "chat.message.created", Payload: []byte(`{}`)}}, markFails: 1}
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, &fakePublisher{}, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()

		time.Sleep(fallbackInterval - time.Nanosecond)
		synctest.Wait()
		require.Equal(t, 1, store.readCount(), "nothing reads it again before the interval")

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		store.mu.Lock()
		defer store.mu.Unlock()
		assert.Empty(t, store.rows, "the retry marks it, with no commit to wake the relay")
	})
}

func TestRelay_Run_AFailedReadIsRetriedAtTheFallbackInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{err: errors.New("disk gone")}
		pub := &fakePublisher{}
		var commits wake.Broadcast
		relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		synctest.Wait()
		atStart := store.readCount()

		time.Sleep(2 * fallbackInterval)
		synctest.Wait()
		assert.Equal(t, atStart+2, store.readCount(), "each failed read retries after the interval")
		assert.Empty(t, pub.topics())
	})
}

// settlingPublisher hands each row's settle func to the test, as a bus whose handlers return when the test says.
type settlingPublisher struct{ handed chan func(error) }

func (p *settlingPublisher) PublishTracked(_ context.Context, _, _ string, _ any, settled func(error)) error {
	p.handed <- settled
	return nil
}

// A stop ends the relay's context while handlers still finish; an unmarked row would run them again at the next start,
// and one that was dead-lettered would be pending as well.
func TestRelay_AHandlerThatReturnsAfterTheRelayStopped_StillMarksItsRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memStore{rows: []outbox.Entry{{ID: "e1", Topic: "ticket.created"}}}
		pub := &settlingPublisher{handed: make(chan func(error), 1)}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go func() { _ = outbox.NewRelay(store, pub, outbox.RelayConfig{Logger: testutil.DiscardLogger()}).Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
		settled := <-pub.handed

		stop()
		synctest.Wait()
		settled(nil)

		assert.Empty(t, store.rows)
	})
}

// hookedStore runs a hook once after a read or a mark returned from the database, before the relay goes on.
type hookedStore struct {
	*memStore
	afterRead, afterMark func()
}

func (h *hookedStore) Unpublished(ctx context.Context, limit int) ([]outbox.Entry, error) {
	rows, err := h.memStore.Unpublished(ctx, limit)
	if f := h.afterRead; f != nil && len(rows) > 0 {
		h.afterRead = nil
		f()
	}
	return rows, err
}

func (h *hookedStore) MarkPublished(ctx context.Context, id string) error {
	err := h.memStore.MarkPublished(ctx, id)
	if f := h.afterMark; f != nil {
		h.afterMark = nil
		f()
	}
	return err
}

// A replay puts the row back between its mark and the relay noting that it settled. The replay's own commit is spent on
// a read that finds the row still in flight, so the relay has to read once more by itself, whichever of the two is first.
func TestRelay_ARowReplayedAsItSettles_IsHandedOutAgainWithNoOtherCommit(t *testing.T) {
	for _, settledFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("noted as settled before the read looks at the row: %t", settledFirst), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				row := outbox.Entry{ID: "e1", Topic: "ticket.created"}
				store := &hookedStore{memStore: &memStore{rows: []outbox.Entry{row}}}
				pub := &settlingPublisher{handed: make(chan func(error), 2)}
				var commits wake.Broadcast
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				relay := outbox.NewRelay(store, pub, outbox.RelayConfig{Wake: commits.Next, Logger: testutil.DiscardLogger()})
				go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
				settled := <-pub.handed

				noted := make(chan struct{})
				if settledFirst {
					store.afterRead = func() { close(noted); time.Sleep(time.Nanosecond) }
				}
				store.afterMark = func() {
					store.mu.Lock()
					store.rows = append(store.rows, row)
					store.mu.Unlock()
					commits.Notify()
					if settledFirst {
						<-noted
						return
					}
					time.Sleep(time.Nanosecond)
				}
				settled(nil)
				time.Sleep(time.Second)
				synctest.Wait()

				assert.Len(t, pub.handed, 1, "the replayed row went out again")
			})
		})
	}
}

func isPublished(t *testing.T, db *sql.DB, id string) bool {
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(1) FROM outbox WHERE id = ? AND published = 1`, id).Scan(&n))
	return n == 1
}

// A crash while the handler still has the event must leave the row for the next boot to deliver.
func TestRelay_ARowStaysUnpublishedUntilItsHandlerReturns(t *testing.T) {
	db := migrated.DB(t)
	st := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	ctx := context.Background()
	opts := inprocess.Options{Logger: testutil.DiscardLogger(), DedupeStore: st.ProcessedEvents}

	before := inprocess.New(opts)
	started, release := make(chan struct{}), make(chan struct{})
	require.NoError(t, before.SubscribeWithConsumer(ctx, "slow", "ticket.created", func(context.Context, eventbus.Event) error {
		close(started)
		<-release
		return nil
	}))
	t.Cleanup(func() { _ = before.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	t.Cleanup(func() { close(release) })
	insertRow(t, db, "row-1", "ticket.created", 0, 1000)

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- outbox.NewRelay(st.Outbox, before, outbox.RelayConfig{Interval: time.Hour, Logger: testutil.DiscardLogger()}).Run(runCtx)
	}()
	<-started
	require.Never(t, func() bool { return isPublished(t, db, "row-1") }, 200*time.Millisecond, 10*time.Millisecond,
		"the row is marked while its handler has not returned")
	cancel()
	require.NoError(t, <-done)

	after := inprocess.New(opts)
	t.Cleanup(func() { _ = after.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	var handled atomic.Int32
	require.NoError(t, after.SubscribeWithConsumer(ctx, "slow", "ticket.created", func(context.Context, eventbus.Event) error {
		handled.Add(1)
		return nil
	}))
	runCtx2, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	go func() {
		_ = outbox.NewRelay(st.Outbox, after, outbox.RelayConfig{Interval: time.Hour, Logger: testutil.DiscardLogger()}).Run(runCtx2) //nolint:errcheck // it returns only once the test cancels its context
	}()
	require.Eventually(t, func() bool { return handled.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { return isPublished(t, db, "row-1") }, 2*time.Second, 5*time.Millisecond)
}

type refusingDeadLetters struct {
	*storage.DeadLettersRepo
	refused atomic.Bool
}

func (r *refusingDeadLetters) Put(ctx context.Context, dl deadletter.DeadLetter) error {
	if r.refused.CompareAndSwap(false, true) {
		return errors.New("disk full")
	}
	return r.DeadLettersRepo.Put(ctx, dl)
}

func TestRelay_AnEventWhoseDeadLetterWriteFailsIsDeliveredAgain(t *testing.T) {
	db := migrated.DB(t)
	st := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	ctx := context.Background()
	bus := inprocess.New(inprocess.Options{Logger: testutil.DiscardLogger(), DedupeStore: st.ProcessedEvents,
		DeadLetterStore: &refusingDeadLetters{DeadLettersRepo: st.DeadLetters}})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	var attempts atomic.Int32
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "flaky", "ticket.created", func(context.Context, eventbus.Event) error {
		if attempts.Add(1) == 1 {
			return apperrs.Fatal(errors.New("first try fails"))
		}
		return nil
	}))
	insertRow(t, db, "row-1", "ticket.created", 0, 1000)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		_ = outbox.NewRelay(st.Outbox, bus, outbox.RelayConfig{Interval: 5 * time.Millisecond, Logger: testutil.DiscardLogger()}).Run(runCtx) //nolint:errcheck // it returns only once the test cancels its context
	}()
	require.Eventually(t, func() bool { return attempts.Load() == 2 }, 2*time.Second, 5*time.Millisecond,
		"an event neither handled nor dead-lettered must come again")
	require.Eventually(t, func() bool { return isPublished(t, db, "row-1") }, 2*time.Second, 5*time.Millisecond)
}
