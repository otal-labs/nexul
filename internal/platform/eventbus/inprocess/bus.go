package inprocess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/backoff"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/processed"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Options configures the in-process bus. Zero values get documented defaults.
type Options struct {
	// Logger for lifecycle and failure logs. Defaults to slog.Default().
	Logger *slog.Logger
	// DrainTimeout bounds how long Close waits for in-flight handlers.
	// Defaults to 30s.
	DrainTimeout time.Duration
	// RetryMaxAttempts is the total handler runs, first attempt included.
	// Defaults to 3.
	RetryMaxAttempts int
	// RetryBackoff supplies retry delays. Defaults to 100ms..30s exp + jitter.
	RetryBackoff backoff.Backoff
	// DedupeStore enables the dedupe middleware. Nil disables it.
	DedupeStore processed.Storer
	// DeadLetterStore enables the dead-letter middleware. Nil disables it.
	DeadLetterStore deadletter.Storer
}

// Bus is the in-process event bus; each subscription runs its own middleware chain with its own dedupe scope.
type Bus struct {
	log         *slog.Logger
	drain       time.Duration
	retryMax    int
	backoff     backoff.Backoff
	dedupeStore processed.Storer
	dlStore     deadletter.Storer
	ctx         context.Context
	cancel      context.CancelFunc

	mu     sync.Mutex
	topics map[string][]*subscriber
	// subscribers holds each once, however many topics it takes.
	subscribers []*subscriber
	closed      bool
	wg          sync.WaitGroup
}

// New builds a Bus; each subscriber gets its own chain from addSubscriber, scoping dedupe per subscription.
func New(opts Options) *Bus {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.DrainTimeout <= 0 {
		opts.DrainTimeout = 30 * time.Second
	}
	if opts.RetryMaxAttempts <= 0 {
		opts.RetryMaxAttempts = 3
	}
	if opts.RetryBackoff == (backoff.Backoff{}) {
		opts.RetryBackoff = backoff.Backoff{Base: 100 * time.Millisecond, Max: 30 * time.Second}
	}

	ctx, cancel := context.WithCancel(context.Background())
	return &Bus{
		log:         opts.Logger,
		drain:       opts.DrainTimeout,
		retryMax:    opts.RetryMaxAttempts,
		backoff:     opts.RetryBackoff,
		dedupeStore: opts.DedupeStore,
		dlStore:     opts.DeadLetterStore,
		ctx:         ctx,
		cancel:      cancel,
		topics:      make(map[string][]*subscriber),
	}
}

// Publish marshals payload, builds an envelope (UUIDv7 ID, propagated
// trace_id) and fans it out to every subscriber of topic.
func (b *Bus) Publish(ctx context.Context, topic string, payload any) error {
	ev, err := b.buildEvent(ctx, topic, payload)
	if err != nil {
		return err
	}
	return b.publish(ctx, ev, nil)
}

// PublishWithID publishes under a caller-supplied ID so a crash-redelivered outbox/dead-letter row still dedupes.
func (b *Bus) PublishWithID(ctx context.Context, id, topic string, payload any) error {
	return b.publishAs(ctx, id, topic, payload, false, nil)
}

// PublishTracked is PublishWithID for the outbox's relay, whose events have a row: it calls settled once every subscriber's chain has returned, with the first
// error one returned, so the outbox marks a row only after its handlers ran; a publish that fails settles with its
// error. A subscriber that Close stops before it takes the event never settles it.
func (b *Bus) PublishTracked(ctx context.Context, id, topic string, payload any, settled func(error)) error {
	return b.publishAs(ctx, id, topic, payload, true, settled)
}

func (b *Bus) publishAs(ctx context.Context, id, topic string, payload any, logged bool, settled func(error)) error {
	if id == "" {
		return settleAll(1, settled).fail(errors.New("eventbus: publish with empty id"))
	}
	ev, err := b.buildEvent(ctx, topic, payload)
	if err != nil {
		return settleAll(1, settled).fail(err)
	}
	ev.ID, ev.Logged = id, logged
	return b.publish(ctx, ev, settled)
}

// publish delivers a pre-built envelope to every subscriber of ev.Topic. It is
// the single fan-out path used by Publish and by replay/relay-style producers.
func (b *Bus) publish(ctx context.Context, ev eventbus.Event, settled func(error)) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return settleAll(1, settled).fail(eventbus.ErrClosed)
	}
	subs := make([]*subscriber, 0, len(b.topics[ev.Topic]))
	subs = append(subs, b.topics[ev.Topic]...)
	b.mu.Unlock()

	ack := settleAll(len(subs), settled)
	for i, s := range subs {
		if err := b.deliver(ctx, s, &delivery{ev: ev, ack: ack}); err != nil {
			for range subs[i:] {
				ack.done(err)
			}
			return err
		}
	}
	return nil
}

// settle counts down the subscribers of one delivery; the last to finish calls settled with the first error.
type settle struct {
	mu      sync.Mutex
	left    int
	first   error
	settled func(error)
}

func settleAll(n int, settled func(error)) *settle {
	if settled == nil {
		return nil
	}
	if n == 0 {
		settled(nil)
		return nil
	}
	return &settle{left: n, settled: settled}
}

// fail settles a one-subscriber count with err and returns it.
func (s *settle) fail(err error) error {
	s.done(err)
	return err
}

func (s *settle) done(err error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.first == nil {
		s.first = err
	}
	s.left--
	last := s.left == 0
	s.mu.Unlock()
	if last {
		s.settled(s.first)
	}
}

// SubscribeOption tunes one subscription.
type SubscribeOption func(*subscribeConfig)

type subscribeConfig struct{ skipDedupe bool }

// WithoutDedupe drops the Seen/Record writes for a handler a redelivery cannot harm: it has no durable side effect,
// or a unique constraint already makes its write a no-op. Never for a handler that sends, charges or appends.
func WithoutDedupe() SubscribeOption { return func(c *subscribeConfig) { c.skipDedupe = true } }

// Subscribe registers a fan-out handler for topic; use SubscribeWithConsumer for an explicit dedupe identity.
func (b *Bus) Subscribe(ctx context.Context, topic string, h eventbus.Handler) error {
	return b.subscribe([]string{topic}, "", h, nil)
}

// SubscribeWithConsumer scopes the dedupe middleware to consumer; the label must be stable across restarts.
func (b *Bus) SubscribeWithConsumer(ctx context.Context, consumer, topic string, h eventbus.Handler, opts ...SubscribeOption) error {
	return b.subscribe([]string{topic}, consumer, h, opts)
}

// SubscribeInOrder is SubscribeWithConsumer over several topics whose events h gets in the order they were published in.
// Topics subscribed apart are handled side by side, and an event of one can overtake an earlier one of another. The relay has
// to hand them over in order too: outbox.RelayConfig.Together.
func (b *Bus) SubscribeInOrder(ctx context.Context, consumer string, topics []string, h eventbus.Handler, opts ...SubscribeOption) error {
	return b.subscribe(topics, consumer, h, opts)
}

func (b *Bus) subscribe(topics []string, consumer string, h eventbus.Handler, opts []SubscribeOption) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return eventbus.ErrClosed
	}
	if strings.Contains(consumer, ":") {
		return fmt.Errorf("eventbus: consumer %q has a colon, which ends the consumer in a receipt", consumer)
	}
	if consumer == "" {
		consumer = topics[0] + "#" + strconv.Itoa(len(b.topics[topics[0]]))
	}
	var cfg subscribeConfig
	for _, o := range opts {
		o(&cfg)
	}
	s := b.addSubscriber(consumer, h, cfg)
	b.subscribers = append(b.subscribers, s)
	for _, topic := range topics {
		b.topics[topic] = append(b.topics[topic], s)
	}
	logging.Go(b.log, "subscriber", func() { s.run() })
	return nil
}

// Close stops accepting work, drains in-flight handlers under DrainTimeout,
// then cancels anything still unfinished (nacked for next boot). Idempotent.
func (b *Bus) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	for _, s := range b.subscribers {
		close(s.stop)
	}
	b.mu.Unlock()

	done := make(chan struct{})
	logging.Go(b.log, "bus drain", func() {
		b.wg.Wait()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-time.After(b.drain):
		b.cancel()
		select {
		case <-done:
			return eventbus.ErrDrainTimeout
		case <-time.After(b.drain):
			return eventbus.ErrDrainTimeout
		}
	}
}

// Behind names topic's consumers with the most events not yet handled, none when nothing waits.
func (b *Bus) Behind(topic string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var names []string
	most := int64(1)
	for _, s := range b.topics[topic] {
		n := s.waiting.Load()
		if n > most {
			names, most = nil, n
		}
		if n == most {
			names = append(names, s.consumer)
		}
	}
	return names
}

// addSubscriber builds the subscriber's own chain; a shared dedupe scope would make the first to run skip the rest.
func (b *Bus) addSubscriber(consumer string, h eventbus.Handler, cfg subscribeConfig) *subscriber {
	b.wg.Add(1)
	return &subscriber{
		consumer: consumer,
		ch:       make(chan *delivery, eventbus.SubscriberBuffer),
		relayed:  make(chan *delivery, eventbus.SubscriberBuffer),
		stop:     make(chan struct{}),
		chain:    b.buildChain(h, consumer, cfg),
		bus:      b,
	}
}

func (b *Bus) buildChain(h eventbus.Handler, consumer string, cfg subscribeConfig) eventbus.Handler {
	mw := make([]eventbus.Middleware, 0, 4)
	if b.dlStore != nil {
		mw = append(mw, NewDeadLetter(b.dlStore, b.log))
	}
	mw = append(mw, NewRetry(RetryConfig{MaxAttempts: b.retryMax, Backoff: b.backoff}))
	if b.dedupeStore != nil && !cfg.skipDedupe {
		mw = append(mw, NewDedupe(processed.Scope(b.dedupeStore, consumer)))
	}
	mw = append(mw, Recover())
	return eventbus.Chain(h, mw...)
}

func (b *Bus) buildEvent(ctx context.Context, topic string, payload any) (eventbus.Event, error) {
	data, err := jsonx.Marshal(payload)
	if err != nil {
		return eventbus.Event{}, fmt.Errorf("marshal payload: %w", err)
	}
	traceID := logging.TraceIDFromCtx(ctx)
	if traceID == "" {
		traceID = logging.NewTraceID()
	}
	data, audience := eventbus.SplitAudience(data)
	return eventbus.Event{
		ID:        logging.NewTraceID(),
		TraceID:   traceID,
		HeldTo:    eventbus.HeldTo(ctx),
		Narrowed:  eventbus.Narrowed(ctx),
		Topic:     topic,
		Timestamp: time.Now().UTC(),
		Payload:   data,
		Audience:  audience,
	}, nil
}

// deliver sends ev to one subscriber, honoring ctx cancellation and the
// subscriber's stop signal so a concurrent Close never deadlocks a publish.
func (b *Bus) deliver(ctx context.Context, s *subscriber, d *delivery) error {
	s.waiting.Add(1)
	buffer := s.ch
	if d.ack != nil {
		buffer = s.relayed
	}
	select {
	case buffer <- d:
		return nil
	case <-ctx.Done():
		s.waiting.Add(-1)
		return ctx.Err()
	case <-s.stop:
		s.waiting.Add(-1)
		return nil
	}
}
