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

// Relay polls the outbox store and publishes unpublished entries. It is a
// goroutine started by the composition root.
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
}

// RelayConfig tunes the outbox relay. Zero values get the documented
// defaults.
type RelayConfig struct {
	// Interval is the fallback poll that retries a failed publish; a commit wakes the relay sooner. Default 5s.
	Interval time.Duration
	// BatchSize is the max entries relayed per poll. Default 100.
	BatchSize int
	// Wake returns a channel that closes at the next commit, so a committed row need not wait for the fallback poll.
	// Optional; nil leaves only the fallback.
	Wake func() <-chan struct{}
	// Logger for failed flushes. Default slog.Default().
	Logger *slog.Logger
}

// NewRelay builds a Relay. Defaults: 5s fallback poll, batch of 100, slog.Default.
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
	}
}

// Run flushes at start, after every commit, and on each fallback tick until ctx is cancelled. A failed flush is
// logged and retried on the next tick so a transient publish error never loses a row.
func (r *Relay) Run(ctx context.Context) error {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		committed := r.wake()
		if err := r.flush(ctx); err != nil {
			r.log.Error("outbox relay flush", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-committed:
		}
	}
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
			return
		}
		if err := r.store.MarkPublished(ctx, id); err != nil {
			r.log.Error("outbox mark", "id", id, "err", err)
		}
	}
}
