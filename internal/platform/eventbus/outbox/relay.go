package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Publisher delivers an entry onto the bus under the row's ID, so a redelivered row dedupes, and calls settled once
// every subscriber's handler returned for it, or with the error when the publish fails.
type Publisher interface {
	PublishTracked(ctx context.Context, id, topic string, payload any, settled func(error)) error
}

// Relay publishes unpublished outbox entries whenever a commit wakes it. It is a goroutine started by the composition
// root.
type Relay struct {
	store     Storer
	publisher Publisher
	interval  time.Duration
	batchSize int
	wake      func() <-chan struct{}
	log       *slog.Logger

	mu sync.Mutex
	// inflight holds the rows handed to the bus whose handlers have not all returned; settled, those that since have.
	inflight map[string]bool
	settled  []string
	// failed carries a delivery that failed after its publish returned, which no commit announces.
	failed chan struct{}
}

// RelayConfig tunes the outbox relay. Zero values get the documented
// defaults.
type RelayConfig struct {
	// Interval is how long a failed publish or delivery waits before the relay reads again. Default 5s.
	Interval time.Duration
	// BatchSize is the max entries relayed per poll. Default 100.
	BatchSize int
	// Wake returns a channel that closes at the next commit, which is when a row gets queued. Optional; nil reads only at
	// start and on a retry.
	Wake func() <-chan struct{}
	// Logger for failed flushes. Default slog.Default().
	Logger *slog.Logger
}

// NewRelay builds a Relay. Defaults: 5s retry, batch of 100, slog.Default.
func NewRelay(store Storer, p Publisher, cfg RelayConfig) *Relay {
	if cfg.Interval <= 0 {
		cfg.Interval = 5 * time.Second
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 100
	}
	if cfg.Wake == nil {
		cfg.Wake = func() <-chan struct{} { return nil }
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Relay{
		store:     store,
		publisher: p,
		interval:  cfg.Interval,
		batchSize: cfg.BatchSize,
		wake:      cfg.Wake,
		log:       cfg.Logger,
		inflight:  map[string]bool{},
		failed:    make(chan struct{}, 1),
	}
}

// Run flushes at start and after every commit until ctx is cancelled, so an idle relay reads nothing. A failed flush
// or delivery reads again once the interval passes, so a transient error never loses a row.
func (r *Relay) Run(ctx context.Context) error {
	var retry <-chan time.Time
	for {
		committed := r.wake()
		if err := r.flush(ctx); err != nil {
			r.log.Error("outbox relay flush", "err", err)
			retry = r.retryAfter(retry)
		}
		for waiting := true; waiting; {
			select {
			case <-ctx.Done():
				return nil
			case <-r.failed:
				retry = r.retryAfter(retry)
			case <-retry:
				retry, waiting = nil, false
			case <-committed:
				waiting = false
			}
		}
	}
}

// retryAfter keeps a retry already set, so failures that keep coming never put it off.
func (r *Relay) retryAfter(set <-chan time.Time) <-chan time.Time {
	if set != nil {
		return set
	}
	return time.After(r.interval)
}

// flush hands each unpublished row to the bus once; the row is marked published only after every handler returned
// for it, so a crash or a failed handler chain leaves it for the next flush. Rows settled since the last flush are
// forgotten before the read, so a stale read cannot hand a row out twice.
func (r *Relay) flush(ctx context.Context) error {
	r.mu.Lock()
	for _, id := range r.settled {
		delete(r.inflight, id)
	}
	r.settled = r.settled[:0]
	// Rows in flight widen the read by as many, so a topic whose handlers are slow holds back none of the rows behind it.
	limit := r.batchSize + len(r.inflight)
	r.mu.Unlock()

	batch, err := r.store.Unpublished(ctx, limit)
	if err != nil {
		return fmt.Errorf("outbox next batch: %w", err)
	}
	for _, e := range batch {
		r.mu.Lock()
		busy := r.inflight[e.ID]
		r.inflight[e.ID] = true
		r.mu.Unlock()
		if busy {
			continue
		}
		if err := r.publisher.PublishTracked(eventbus.WithNarrowed(eventbus.WithHeldTo(ctx, e.HeldTo), e.Narrowed), e.ID, e.Topic, json.RawMessage(e.Payload), r.settle(ctx, e.ID)); err != nil {
			return fmt.Errorf("outbox publish %s: %w", e.ID, err)
		}
	}
	return nil
}

// settle marks the row once its handlers all returned without error; either way the next flush may read it again.
func (r *Relay) settle(ctx context.Context, id string) func(error) {
	return func(err error) {
		defer func() {
			r.mu.Lock()
			r.settled = append(r.settled, id)
			r.mu.Unlock()
		}()
		if err != nil {
			r.log.Warn("outbox delivery failed, the row is sent again", "id", id, "err", err)
			r.retry()
			return
		}
		if err := r.store.MarkPublished(ctx, id); err != nil {
			r.log.Error("outbox mark", "id", id, "err", err)
			r.retry()
		}
	}
}

// retry asks Run to read again after the interval; one request already waiting covers this one.
func (r *Relay) retry() {
	select {
	case r.failed <- struct{}{}:
	default:
	}
}
