package inprocess

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/backoff"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

func newTestBus() *Bus {
	return New(Options{Logger: testutil.DiscardLogger()})
}

func TestBus_Publish_DeliversEnvelope(t *testing.T) {
	bus := newTestBus()
	defer func() { require.NoError(t, bus.Close()) }()
	got := make(chan eventbus.Event, 1)
	topic := "doc.created"
	require.NoError(t, bus.Subscribe(context.Background(), topic, func(ctx context.Context, ev eventbus.Event) error {
		got <- ev
		return nil
	}))

	type payload struct{ Name string }
	require.NoError(t, bus.Publish(context.Background(), topic, payload{Name: "spec"}))

	ev := <-got
	assert.Equal(t, topic, ev.Topic)
	assert.NotEmpty(t, ev.ID)
	assert.NotEmpty(t, ev.TraceID)
	assert.False(t, ev.Timestamp.IsZero())
	var p payload
	require.NoError(t, json.Unmarshal(ev.Payload, &p))
	assert.Equal(t, "spec", p.Name)
}

func TestBus_Publish_PropagatesTraceID(t *testing.T) {
	bus := newTestBus()
	defer func() { require.NoError(t, bus.Close()) }()
	got := make(chan eventbus.Event, 1)
	require.NoError(t, bus.Subscribe(context.Background(), "t", func(ctx context.Context, ev eventbus.Event) error {
		assert.Equal(t, ev.TraceID, logging.TraceIDFromCtx(ctx))
		got <- ev
		return nil
	}))

	ctx := logging.CtxWithTraceID(context.Background(), "trace-abc")
	require.NoError(t, bus.Publish(ctx, "t", "x"))
	assert.Equal(t, "trace-abc", (<-got).TraceID)
}

func TestBus_Publish_NoSubscribersIsNoop(t *testing.T) {
	bus := newTestBus()
	defer func() { require.NoError(t, bus.Close()) }()
	require.NoError(t, bus.Publish(context.Background(), "nobody.listens", "x"))
}

func TestBus_ClosedRejectsOperations(t *testing.T) {
	bus := newTestBus()
	require.NoError(t, bus.Close())
	require.NoError(t, bus.Close())

	ctx := context.Background()
	require.ErrorIs(t, bus.Publish(ctx, "t", "x"), eventbus.ErrClosed)
	require.ErrorIs(t, bus.Subscribe(ctx, "t", func(ctx context.Context, ev eventbus.Event) error { return nil }), eventbus.ErrClosed)
}

func TestBus_RetryableHandler_SucceedsAfterTransientFailure(t *testing.T) {
	bus := New(Options{
		Logger:           testutil.DiscardLogger(),
		RetryMaxAttempts: 3,
		RetryBackoff:     backoff.Backoff{Base: time.Millisecond, Max: time.Millisecond, Exact: true},
	})
	defer func() { require.NoError(t, bus.Close()) }()
	var calls atomic.Int32
	succeeded := make(chan struct{})
	require.NoError(t, bus.Subscribe(context.Background(), "t", func(ctx context.Context, ev eventbus.Event) error {
		if calls.Add(1) < 3 {
			return errBoom
		}
		close(succeeded)
		return nil
	}))
	require.NoError(t, bus.Publish(context.Background(), "t", "x"))
	<-succeeded
}

// A post, its edit and its delete are topics of their own: side by side, the edit of a slow post is handled before it.
func TestBus_SubscribeInOrder_NothingOvertakesAnEarlierEventOfAnotherTopic(t *testing.T) {
	bus := newTestBus()
	topics := []string{"message.created", "message.updated", "message.deleted"}
	var got []string
	require.NoError(t, bus.SubscribeInOrder(t.Context(), "live", topics, func(_ context.Context, ev eventbus.Event) error {
		if ev.Topic == topics[0] {
			time.Sleep(time.Millisecond)
		}
		got = append(got, ev.Topic)
		return nil
	}))
	var want []string
	for range 20 {
		for _, topic := range topics {
			require.NoError(t, bus.PublishTracked(t.Context(), logging.NewTraceID(), topic, "x", func(err error) { assert.NoError(t, err) }))
			want = append(want, topic)
		}
	}
	for _, topic := range topics {
		require.Eventually(t, func() bool { return len(bus.Behind(topic)) == 0 }, 5*time.Second, time.Millisecond)
	}
	require.NoError(t, bus.Close(), "one subscriber on three topics is stopped once")
	assert.Equal(t, want, got)
}
