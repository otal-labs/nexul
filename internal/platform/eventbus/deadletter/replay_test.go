package deadletter_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

type recordingPublisher struct {
	mu            sync.Mutex
	topics        []string
	payloads      []json.RawMessage
	ids           []string
	failOnPublish bool
}

func (r *recordingPublisher) Publish(ctx context.Context, topic string, payload any) error {
	return r.publish("", topic, payload)
}

func (r *recordingPublisher) PublishWithID(ctx context.Context, id, topic string, payload any) error {
	return r.publish(id, topic, payload)
}

func (r *recordingPublisher) publish(id, topic string, payload any) error {
	if r.failOnPublish {
		return errors.New("publish refused")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.topics = append(r.topics, topic)
	r.payloads = append(r.payloads, payload.(json.RawMessage))
	r.ids = append(r.ids, id)
	return nil
}

func (r *recordingPublisher) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.topics)
}

func TestReplay_PublishesPayloadAndDeletes(t *testing.T) {
	a := testutil.NewStore(t).DeadLetters
	ctx := context.Background()
	require.NoError(t, a.Put(ctx, deadletter.DeadLetter{ID: "dl-1", Topic: "order.created", Payload: []byte(`{"n":1}`), Error: "e" + deadletter.UnloggedNote, Attempts: 2}))

	pub := &recordingPublisher{}
	require.NoError(t, deadletter.Replay(ctx, a, pub, "dl-1"))

	assert.Equal(t, 1, pub.calls())
	assert.Equal(t, []string{"order.created"}, pub.topics)
	assert.Equal(t, `{"n":1}`, string(pub.payloads[0]))
	assert.Equal(t, []string{"dl-1"}, pub.ids, "replay must preserve the dead letter's ID as the bus event ID")

	_, err := a.Get(ctx, "dl-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestReplay_MissingDeadLetter_ReturnsNotFound(t *testing.T) {
	a := testutil.NewStore(t).DeadLetters
	pub := &recordingPublisher{}
	err := deadletter.Replay(context.Background(), a, pub, "nope")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, 0, pub.calls())
}

func TestReplay_PublishFailure_KeepsDeadLetter(t *testing.T) {
	a := testutil.NewStore(t).DeadLetters
	ctx := context.Background()
	require.NoError(t, a.Put(ctx, deadletter.DeadLetter{ID: "dl-1", Topic: "t", Payload: []byte(`{}`), Error: "e" + deadletter.UnloggedNote, Attempts: 1}))

	pub := &recordingPublisher{failOnPublish: true}
	err := deadletter.Replay(ctx, a, pub, "dl-1")
	require.Error(t, err)

	dl, gerr := a.Get(ctx, "dl-1")
	require.NoError(t, gerr)
	assert.Equal(t, "dl-1", dl.ID)
}

// An event published straight on the bus is replayed there. One that had a row, was held to fewer tools, or is so old that
// its receipts are gone would do more than it did the first time, so without a row it is refused and stays.
func TestReplay_AnEventWhoseRowIsLost_IsRefused(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		ctx     func(context.Context) context.Context
		logged  bool
		age     time.Duration
		refused bool
	}{
		{"never held", ids.New(), func(ctx context.Context) context.Context { return ctx }, false, 0, false},
		{"held to ask-first tools", ids.New(), func(ctx context.Context) context.Context { return eventbus.WithHeldTo(ctx, []string{"stack_deploy"}) }, false, 0, true},
		{"set off by a narrowed run", ids.New(), func(ctx context.Context) context.Context { return eventbus.WithNarrowed(ctx, true) }, false, 0, true},
		{"older than the log keeps rows", ids.New(), func(ctx context.Context) context.Context { return ctx }, false, eventbus.LogRetention + time.Hour, true},
		{"an old event replayed and failed again", idAt(t, time.Now().Add(-eventbus.LogRetention-time.Hour)), func(ctx context.Context) context.Context { return ctx }, false, 0, true},
		{"young, from a row that is gone", ids.New(), func(ctx context.Context) context.Context { return ctx }, true, 0, true},
		{"from a row that is gone, under an id made from a key", ids.From("a key"), func(ctx context.Context) context.Context { return ctx }, true, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := migrated.DB(t)
			store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
			letters := &watchedDeadLetters{DeadLettersRepo: store.DeadLetters, put: make(chan struct{}, 1)}
			bus := inprocess.New(inprocess.Options{Logger: testutil.DiscardLogger(), DedupeStore: store.ProcessedEvents, DeadLetterStore: letters})
			runs := make(chan struct{}, 2)
			require.NoError(t, bus.SubscribeWithConsumer(t.Context(), "starts-work", "voice.huddle_ended", func(context.Context, eventbus.Event) error {
				runs <- struct{}{}
				if len(runs) == 1 {
					return apperrs.Fatal(errors.New("first try fails"))
				}
				return nil
			}))
			publish := bus.PublishWithID
			if tt.logged {
				publish = func(ctx context.Context, id, topic string, payload any) error {
					return bus.PublishTracked(ctx, id, topic, payload, func(error) {})
				}
			}
			require.NoError(t, publish(tt.ctx(t.Context()), tt.id, "voice.huddle_ended", struct{}{}))
			<-letters.put
			_, err := db.Exec(`UPDATE dead_letters SET created_at = ?`, time.Now().Add(-tt.age).Unix())
			require.NoError(t, err)

			err = deadletter.Replay(t.Context(), store.DeadLetters, bus, tt.id)
			require.NoError(t, bus.Close())

			_, kept := store.DeadLetters.Get(t.Context(), tt.id)
			if !tt.refused {
				require.NoError(t, err)
				assert.ErrorIs(t, kept, apperrs.ErrNotFound)
				return
			}
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.NoError(t, kept, "the dead letter stays")
			assert.Len(t, runs, 1, "the handler does not run again")
		})
	}
}

// idAt is a UUIDv7 minted at at.
func idAt(t *testing.T, at time.Time) string {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	ms := at.UnixMilli()
	for i := range 6 {
		id[i] = byte(ms >> (40 - 8*i))
	}
	return id.String()
}

// watchedDeadLetters counts dead-letter writes.
type watchedDeadLetters struct {
	*storage.DeadLettersRepo
	puts atomic.Int32
	put  chan struct{}
}

func (w *watchedDeadLetters) Put(ctx context.Context, dl deadletter.DeadLetter) error {
	err := w.DeadLettersRepo.Put(ctx, dl)
	w.puts.Add(1)
	if w.put != nil {
		w.put <- struct{}{}
	}
	return err
}

func TestReplay_AnEventThatFailsAgainKeepsItsDeadLetter(t *testing.T) {
	st := testutil.NewStore(t)
	dls := &watchedDeadLetters{DeadLettersRepo: st.DeadLetters}
	ctx := context.Background()
	bus := inprocess.New(inprocess.Options{Logger: testutil.DiscardLogger(), DedupeStore: st.ProcessedEvents, DeadLetterStore: dls})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	var attempts atomic.Int32
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "failing", "ticket.created", func(context.Context, eventbus.Event) error {
		attempts.Add(1)
		return apperrs.Fatal(errors.New("still broken"))
	}))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		_ = outbox.NewRelay(st.Outbox, bus, outbox.RelayConfig{Wake: st.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: testutil.DiscardLogger()}).Run(runCtx) //nolint:errcheck // it returns only once the test cancels its context
	}()
	require.NoError(t, st.Outbox.Record(ctx, "", eventbus.OutboxEvent{ID: "ev-1", Topic: "ticket.created", Payload: map[string]string{}}))
	// The relay marks the row only after the chain that dead-lettered it returns: replay refuses a row still being
	// delivered, and stopping the relay before the mark leaves a dead letter whose event still waits in the outbox.
	settledAfter := func(puts int32) func() bool {
		return func() bool {
			rows, err := st.Outbox.Unpublished(ctx, 1)
			return err == nil && len(rows) == 0 && dls.puts.Load() == puts
		}
	}
	require.Eventually(t, settledAfter(1), 2*time.Second, time.Millisecond)

	require.NoError(t, deadletter.Replay(ctx, dls, bus, "ev-1"))
	require.Eventually(t, settledAfter(2), 2*time.Second, time.Millisecond)

	dl, err := dls.Get(ctx, "ev-1")
	require.NoError(t, err, "the replayed event failed again, so its dead letter must stay")
	assert.Equal(t, "ev-1", dl.ID)
	assert.Equal(t, int32(2), attempts.Load())
}
