package deadletter_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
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
	require.NoError(t, a.Put(ctx, deadletter.DeadLetter{ID: "dl-1", Topic: "order.created", Payload: []byte(`{"n":1}`), Error: "e", Attempts: 2}))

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
	require.NoError(t, a.Put(ctx, deadletter.DeadLetter{ID: "dl-1", Topic: "t", Payload: []byte(`{}`), Error: "e", Attempts: 1}))

	pub := &recordingPublisher{failOnPublish: true}
	err := deadletter.Replay(ctx, a, pub, "dl-1")
	require.Error(t, err)

	dl, gerr := a.Get(ctx, "dl-1")
	require.NoError(t, gerr)
	assert.Equal(t, "dl-1", dl.ID)
}

// watchedDeadLetters counts dead-letter writes.
type watchedDeadLetters struct {
	*storage.DeadLettersRepo
	puts atomic.Int32
}

func (w *watchedDeadLetters) Put(ctx context.Context, dl deadletter.DeadLetter) error {
	defer w.puts.Add(1)
	return w.DeadLettersRepo.Put(ctx, dl)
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
