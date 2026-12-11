package inprocess

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/processed"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
)

// TestPublishPanic_DeadLetter_Replay is the ws-02 acceptance scenario:
// publish -> handler panics -> stack logged, dead letter written, the next event
// still handled -> replay succeeds.
func TestPublishPanic_DeadLetter_Replay(t *testing.T) {
	ctx := context.Background()
	st := testutil.NewStore(t)
	pStore := st.ProcessedEvents
	dlStore := st.DeadLetters

	var logs syncBuffer
	bus := New(Options{
		Logger:           slog.New(slog.NewJSONHandler(&logs, nil)),
		RetryMaxAttempts: 2,
		RetryBackoff:     NewBackoff(time.Millisecond, time.Millisecond, nil),
		DedupeStore:      pStore,
		DeadLetterStore:  dlStore,
	})
	after := make(chan struct{}, 1)
	require.NoError(t, bus.Subscribe(ctx, "order.created", func(ctx context.Context, ev eventbus.Event) error {
		if strings.Contains(string(ev.Payload), `"order":7`) {
			panic("handler bug")
		}
		after <- struct{}{}
		return nil
	}))
	require.NoError(t, bus.Publish(ctx, "order.created", map[string]any{"order": 7}))
	require.NoError(t, bus.Publish(ctx, "order.created", map[string]any{"order": 8}))

	require.Eventually(t, func() bool {
		rows, err := dlStore.List(ctx, 10, 0)
		return err == nil && len(rows) == 1
	}, 2*time.Second, 10*time.Millisecond)
	select {
	case <-after:
	case <-time.After(2 * time.Second):
		t.Fatal("the subscriber stopped receiving after a panic")
	}
	require.NoError(t, bus.Close())
	assert.Equal(t, 2, strings.Count(logs.String(), `"msg":"event handler panicked"`), "one line per attempt")
	assert.Contains(t, logs.String(), "integration_test.go", "the line carries the stack")

	rows, err := dlStore.List(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	dl := rows[0]
	assert.Equal(t, "order.created", dl.Topic)
	assert.Equal(t, 2, dl.Attempts)
	assert.Contains(t, dl.Error, "panic")

	bus2 := New(Options{
		Logger:           testutil.DiscardLogger(),
		RetryMaxAttempts: 2,
		RetryBackoff:     NewBackoff(time.Millisecond, time.Millisecond, nil),
		DedupeStore:      pStore,
		DeadLetterStore:  dlStore,
	})
	defer func() { require.NoError(t, bus2.Close()) }()
	got := make(chan eventbus.Event, 1)
	require.NoError(t, bus2.Subscribe(ctx, "order.created", func(ctx context.Context, ev eventbus.Event) error {
		got <- ev
		return nil
	}))

	require.NoError(t, deadletter.Replay(ctx, dlStore, bus2, dl.ID))

	select {
	case ev := <-got:
		var p map[string]any
		require.NoError(t, json.Unmarshal(ev.Payload, &p))
		assert.Equal(t, float64(7), p["order"])
	case <-time.After(time.Second):
		t.Fatal("replayed event not delivered")
	}
	_, err = dlStore.Get(ctx, dl.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestBus_Dedupe_ScopedPerSubscriber proves the dedupe middleware is scoped
// per subscriber: each subscriber of the same topic processes an event exactly
// once, while a redelivery to the same subscriber is still skipped.
func TestBus_Dedupe_ScopedPerSubscriber(t *testing.T) {
	ctx := context.Background()
	st := testutil.NewStore(t)
	bus := New(Options{
		Logger:      testutil.DiscardLogger(),
		DedupeStore: st.ProcessedEvents,
	})
	defer func() { require.NoError(t, bus.Close()) }()

	var a, b atomic.Int32
	aLast, bLast := make(chan struct{}), make(chan struct{})
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "consumer-a", "dup.t", func(ctx context.Context, ev eventbus.Event) error {
		a.Add(1)
		if ev.ID == "e2" {
			close(aLast)
		}
		return nil
	}))
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "consumer-b", "dup.t", func(ctx context.Context, ev eventbus.Event) error {
		b.Add(1)
		if ev.ID == "e2" {
			close(bLast)
		}
		return nil
	}))

	require.NoError(t, bus.PublishWithID(ctx, "e1", "dup.t", "x"))
	require.Eventually(t, func() bool { return a.Load() == 1 && b.Load() == 1 }, time.Second, 10*time.Millisecond)

	require.NoError(t, bus.PublishWithID(ctx, "e1", "dup.t", "x"))
	require.NoError(t, bus.PublishWithID(ctx, "e2", "dup.t", "x"))
	<-aLast
	<-bLast
	assert.Equal(t, int32(2), a.Load(), "the redelivered e1 ran no handler again")
	assert.Equal(t, int32(2), b.Load(), "the redelivered e1 ran no handler again")
}

// TestBus_Dedupe_StableConsumerAcrossRestart proves the subscriber identity
// survives a restart: a consumer that already processed an event (on a
// previous bus, sharing the store) skips the redelivery, while a new consumer
// of the same topic still processes it. This is the outbox crash-redelivery
// semantics the outbox relay depends on.
func TestBus_Dedupe_StableConsumerAcrossRestart(t *testing.T) {
	ctx := context.Background()
	st := testutil.NewStore(t)
	pStore := st.ProcessedEvents

	bus1 := New(Options{Logger: testutil.DiscardLogger(), DedupeStore: pStore})
	var processed1 atomic.Int32
	require.NoError(t, bus1.SubscribeWithConsumer(ctx, "deploy.domain", "deploy.status_changed", func(ctx context.Context, ev eventbus.Event) error {
		processed1.Add(1)
		return nil
	}))
	require.NoError(t, bus1.PublishWithID(ctx, "e1", "deploy.status_changed", "x"))
	require.Eventually(t, func() bool { return processed1.Load() == 1 }, time.Second, 10*time.Millisecond)
	require.NoError(t, bus1.Close())

	bus2 := New(Options{Logger: testutil.DiscardLogger(), DedupeStore: pStore})
	defer func() { require.NoError(t, bus2.Close()) }()
	var live, automations atomic.Int32
	liveLast, automationsLast := make(chan struct{}), make(chan struct{})
	require.NoError(t, bus2.SubscribeWithConsumer(ctx, "deploy.domain", "deploy.status_changed", func(ctx context.Context, ev eventbus.Event) error {
		live.Add(1)
		if ev.ID == "e2" {
			close(liveLast)
		}
		return nil
	}))
	require.NoError(t, bus2.SubscribeWithConsumer(ctx, "automations", "deploy.status_changed", func(ctx context.Context, ev eventbus.Event) error {
		automations.Add(1)
		if ev.ID == "e2" {
			close(automationsLast)
		}
		return nil
	}))

	require.NoError(t, bus2.PublishWithID(ctx, "e1", "deploy.status_changed", "x"))
	require.NoError(t, bus2.PublishWithID(ctx, "e2", "deploy.status_changed", "x"))
	<-liveLast
	<-automationsLast
	assert.Equal(t, int32(1), live.Load(), "consumer that processed e1 before the restart must skip it and run e2")
	assert.Equal(t, int32(2), automations.Load(), "new consumer must still process e1")
}

// TestBus_FanOut_SubscribersRunIndependently proves each subscriber has its
// own dispatch goroutine: two subscribers on the same topic both start
// handling a fanned-out event, neither blocked behind the other.
func TestBus_FanOut_SubscribersRunIndependently(t *testing.T) {
	ctx := context.Background()
	bus := New(Options{Logger: testutil.DiscardLogger()})
	defer func() { require.NoError(t, bus.Close()) }()

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	h := func(ctx context.Context, ev eventbus.Event) error {
		started <- struct{}{}
		<-release
		return nil
	}
	require.NoError(t, bus.Subscribe(ctx, "throttle.t", h))
	require.NoError(t, bus.Subscribe(ctx, "throttle.t", h))

	// One event fans out to both subscribers; if they shared one dispatch
	// goroutine only the first subscriber's handler would start.
	require.NoError(t, bus.Publish(ctx, "throttle.t", "1"))

	require.Eventually(t, func() bool { return len(started) == 2 }, time.Second, 10*time.Millisecond)
	close(release)
}

// TestBus_PublishWithID_UsesSuppliedID proves PublishWithID stamps the given
// ID onto the envelope instead of a fresh one, so outbox redeliveries keep the
// row ID.
func TestBus_PublishWithID_UsesSuppliedID(t *testing.T) {
	bus := newTestBus()
	defer func() { require.NoError(t, bus.Close()) }()
	got := make(chan eventbus.Event, 1)
	require.NoError(t, bus.Subscribe(context.Background(), "t", func(ctx context.Context, ev eventbus.Event) error {
		got <- ev
		return nil
	}))
	require.NoError(t, bus.PublishWithID(context.Background(), "row-42", "t", "x"))
	select {
	case ev := <-got:
		assert.Equal(t, "row-42", ev.ID)
	case <-time.After(time.Second):
		t.Fatal("event not delivered")
	}
	require.Error(t, bus.PublishWithID(context.Background(), "", "t", "x"))
}

// TestDuplicateEvent_ProcessedOnce is the ws-02 acceptance scenario: the same
// event delivered twice must only run its handler once.
func TestDuplicateEvent_ProcessedOnce(t *testing.T) {
	ctx := context.Background()
	st := testutil.NewStore(t)
	pStore := st.ProcessedEvents

	bus := New(Options{Logger: testutil.DiscardLogger(), DedupeStore: pStore})
	defer func() { require.NoError(t, bus.Close()) }()
	got := make(chan eventbus.Event, 2)
	require.NoError(t, bus.Subscribe(ctx, "ticket.status_changed", func(ctx context.Context, ev eventbus.Event) error {
		got <- ev
		return nil
	}))

	ev := eventbus.Event{
		ID:        "dup-event-1",
		TraceID:   "tr-1",
		Topic:     "ticket.status_changed",
		Timestamp: time.Now().UTC(),
		Payload:   json.RawMessage(`{"status":"done"}`),
	}
	next := ev
	next.ID = "dup-event-2"
	require.NoError(t, bus.publish(ctx, ev, nil))
	require.NoError(t, bus.publish(ctx, ev, nil))
	require.NoError(t, bus.publish(ctx, next, nil))

	for _, want := range []string{"dup-event-1", "dup-event-2"} {
		select {
		case delivered := <-got:
			require.Equal(t, want, delivered.ID, "the duplicate is skipped, so the next delivery is the next event")
		case <-time.After(time.Second):
			t.Fatalf("delivery of %s missing", want)
		}
	}
	seen, err := processed.Scope(pStore, "ticket.status_changed#0").Seen(ctx, "dup-event-1")
	require.NoError(t, err)
	assert.True(t, seen)
}

func TestBus_Close_DrainsInFlightHandler(t *testing.T) {
	bus := New(Options{DrainTimeout: time.Second})
	started := make(chan struct{})
	release := make(chan struct{})
	require.NoError(t, bus.Subscribe(context.Background(), "t", func(ctx context.Context, ev eventbus.Event) error {
		close(started)
		<-release
		return nil
	}))
	require.NoError(t, bus.Publish(context.Background(), "t", "x"))
	<-started

	done := make(chan error, 1)
	go func() { done <- bus.Close() }()
	select {
	case err := <-done:
		t.Fatalf("close returned while a handler was in flight: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("close did not return after drain")
	}
}

func TestBus_Close_TimesOutAndCancelsInFlight(t *testing.T) {
	bus := New(Options{DrainTimeout: 50 * time.Millisecond, Logger: testutil.DiscardLogger()})
	started := make(chan struct{})
	require.NoError(t, bus.Subscribe(context.Background(), "t", func(ctx context.Context, ev eventbus.Event) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}))
	require.NoError(t, bus.Publish(context.Background(), "t", "x"))
	<-started

	err := bus.Close()
	require.ErrorIs(t, err, eventbus.ErrDrainTimeout)
}

// TestWithoutDedupe_WritesNoProcessedRow: a subscriber that opts out leaves processed_events alone, one that does not
// still records each event after its handler returns.
func TestWithoutDedupe_WritesNoProcessedRow(t *testing.T) {
	ctx := context.Background()
	st := testutil.NewStore(t)
	bus := New(Options{Logger: testutil.DiscardLogger(), DedupeStore: st.ProcessedEvents})
	defer func() { require.NoError(t, bus.Close()) }()

	handled := make(chan string, 4)
	h := func(ctx context.Context, ev eventbus.Event) error { handled <- ev.ID; return nil }
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "skips", "opt.t", h, WithoutDedupe()))
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "keeps", "opt.t", h))

	// A subscriber runs events one at a time, so once the second is handled the first's chain, Record included, is done.
	for _, id := range []string{"e1", "e2"} {
		require.NoError(t, bus.PublishWithID(ctx, id, "opt.t", map[string]any{}))
	}
	for range 4 {
		select {
		case <-handled:
		case <-time.After(2 * time.Second):
			t.Fatal("event not handled")
		}
	}
	require.Eventually(t, func() bool {
		ok, err := st.ProcessedEvents.Seen(ctx, "keeps:e2")
		return err == nil && ok
	}, 2*time.Second, 5*time.Millisecond)

	skipped, err := st.ProcessedEvents.Seen(ctx, "skips:e1")
	require.NoError(t, err)
	assert.False(t, skipped, "an opted-out subscriber must not record processed events")
	skipped, err = st.ProcessedEvents.Seen(ctx, "skips:e2")
	require.NoError(t, err)
	assert.False(t, skipped)
}

// syncBuffer is a log sink the bus's goroutines write while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
