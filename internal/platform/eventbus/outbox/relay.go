package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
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
	behind    func(topic string) []string
	log       *slog.Logger

	mu sync.Mutex
	// inflight holds the rows handed to the bus until the first read after their handlers have all returned.
	inflight map[string]*flight
	// lanes are by topic; the topics of one group share theirs.
	lanes map[string]*lane
	// failed carries a delivery that failed after its publish returned, which no commit announces.
	failed chan struct{}
	// again carries a settled row that a read passed over since its mark, which no commit announces.
	again chan struct{}
	// room asks for the rows of a lane that was full and has room again.
	room chan struct{}
}

// laneSize is how many rows of one lane may be in flight. Each subscriber takes one lane's topics, so none is handed more rows
// than it buffers for the relay, and a publish never waits for a slow one while other topics' rows stand behind it.
const laneSize = eventbus.SubscriberBuffer

// stuckAfter is how long a lane stays full before the log says which handler it waits on.
const stuckAfter = 5 * time.Minute

// lane counts the rows in flight of a topic, or of the topics that go together. A full one is left out of reads until it is
// half empty, so a long backlog is read in stretches and not once per row.
type lane struct {
	inflight int
	full     bool
	// reopened marks a lane with room again until a read takes it into its flush.
	reopened bool
	// stuck warns once the lane has been full for stuckAfter.
	stuck *time.Timer
}

// flight is one row between its publish and the first read after it settled, or after it failed the first flush.
type flight struct {
	lane *lane
	// marking is set before the row's mark, so a read that finds the row unpublished after it may have found a replay.
	marking, passedOver bool
	settled, failed     bool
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
	// Behind names the handlers of a topic with the most events waiting, for the warning about one that stays full.
	// Optional.
	Behind func(topic string) []string
	// Together are the groups of topics whose rows go out in the order they were written, one group's rows never past each
	// other's. Without it a topic held back for a slow handler lets the others by.
	Together [][]string
	// Logger for failed flushes and stuck topics. Default slog.Default().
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
	if cfg.Behind == nil {
		cfg.Behind = func(string) []string { return nil }
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	lanes := map[string]*lane{}
	for _, topics := range cfg.Together {
		shared := &lane{}
		for _, topic := range topics {
			lanes[topic] = shared
		}
	}
	return &Relay{
		store:     store,
		publisher: p,
		interval:  cfg.Interval,
		batchSize: cfg.BatchSize,
		wake:      cfg.Wake,
		behind:    cfg.Behind,
		log:       cfg.Logger,
		inflight:  map[string]*flight{},
		lanes:     lanes,
		failed:    make(chan struct{}, 1),
		again:     make(chan struct{}, 1),
		room:      make(chan struct{}, 1),
	}
}

// Run flushes at start and after every commit that queues a row until ctx is cancelled, so an idle relay reads nothing.
// A failed flush or delivery reads again once the interval passes, so a transient error never loses a row.
func (r *Relay) Run(ctx context.Context) error {
	var retry <-chan time.Time
	var committed <-chan struct{}
	refill := false
	for {
		// A refill does not read everything, so a commit that landed before it still asks for a flush that does.
		if !refill {
			committed = r.wake()
		}
		if err := r.flush(ctx, refill); err != nil {
			r.log.Error("outbox relay flush", "err", err)
			retry = r.retryAfter(retry)
		}
		refill = false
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
			case <-r.again:
				waiting = false
			case <-r.room:
				refill, waiting = true, false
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

// flush hands each unpublished row to the bus once, reading on until nothing it may hand out is left. A row is marked
// published only after every handler returned for it, so a crash or a failed handler chain leaves it for a later flush.
// A refill stops once the lanes that reopened are full: an earlier flush handed out what stands behind them, and reading
// past a long backlog for each stretch of it would slow the backlog down.
func (r *Relay) flush(ctx context.Context, refill bool) error {
	r.forget(!refill)
	filling := map[*lane]bool{}
	for {
		limit, full := r.window(filling)
		batch, err := r.store.Unpublished(ctx, limit, full...)
		if err != nil {
			return fmt.Errorf("outbox next batch: %w", err)
		}
		if err := r.hand(ctx, batch); err != nil {
			return err
		}
		if len(batch) < limit || refill && r.filled(filling) {
			return nil
		}
		r.forget(false)
	}
}

// forget drops the rows that settled, before a read, so a stale read cannot hand one out twice. One that failed is kept
// until the next whole flush, or a row that keeps failing would be handed out over and over.
func (r *Relay) forget(failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.inflight, func(_ string, f *flight) bool { return f.settled && (failed || !f.failed) })
}

// filled reports whether every lane in filling is full.
func (r *Relay) filled(filling map[*lane]bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for l := range filling {
		if !l.full {
			return false
		}
	}
	return true
}

// window is the next read: how many rows, and which topics to leave out as their lanes are full. Rows in flight widen
// it by as many, so they hold back none behind them. A lane that reopened joins filling, the lanes this flush is to fill,
// and gives its mark up: one that then drains with nothing left to fill it would have every later refill read on past it.
func (r *Relay) window(filling map[*lane]bool) (limit int, full []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	limit = r.batchSize
	for _, f := range r.inflight {
		if !f.lane.full {
			limit++
		}
	}
	for topic, l := range r.lanes {
		if l.reopened {
			filling[l], l.reopened = true, false
		}
		if l.full {
			full = append(full, topic)
		}
	}
	return limit, full
}

func (r *Relay) hand(ctx context.Context, batch []Entry) error {
	// Passed by once, a lane is passed by for the whole batch: one that empties meanwhile would take a later row first.
	passed := map[*lane]bool{}
	for _, e := range batch {
		l := r.laneOf(e.Topic)
		if passed[l] {
			continue
		}
		taken, room := r.take(e, l)
		passed[l] = !room
		if !taken {
			continue
		}
		if err := r.publisher.PublishTracked(eventbus.WithNarrowed(eventbus.WithHeldTo(ctx, e.HeldTo), e.Narrowed), e.ID, e.Topic, json.RawMessage(e.Payload), r.settle(ctx, e.ID)); err != nil {
			return fmt.Errorf("outbox publish %s: %w", e.ID, err)
		}
	}
	return nil
}

func (r *Relay) laneOf(topic string) *lane {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.lanes[topic]
	if l == nil {
		l = &lane{}
		r.lanes[topic] = l
	}
	return l
}

// take puts the row in flight unless it already is or its lane is full; room is false for the full lane.
func (r *Relay) take(e Entry, l *lane) (taken, room bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, busy := r.inflight[e.ID]; busy {
		f.passedOver = f.passedOver || f.marking
		if f.settled && !f.failed {
			signal(r.again)
		}
		return false, true
	}
	if l.full {
		return false, false
	}
	l.inflight++
	if l.inflight == laneSize {
		l.full, l.reopened = true, false
		l.stuck = time.AfterFunc(stuckAfter, func() {
			defer logging.Recover(r.log, "outbox stuck topic")
			r.warnStuck(e.Topic)
		})
	}
	r.inflight[e.ID] = &flight{lane: l}
	return true, true
}

// settle marks the row once its handlers all returned without error; either way the next flush may read it again.
func (r *Relay) settle(ctx context.Context, id string) func(error) {
	return func(err error) {
		if err != nil {
			r.log.Warn("outbox delivery failed, the row is sent again", "id", id, "err", err)
			r.land(id, false)
			signal(r.failed)
			return
		}
		r.mu.Lock()
		r.inflight[id].marking = true
		r.mu.Unlock()
		// The handlers are done whether or not the server is stopping, and an unmarked row would run them again.
		if err := r.store.MarkPublished(context.WithoutCancel(ctx), id); err != nil {
			r.log.Error("outbox mark", "id", id, "err", err)
			r.land(id, false)
			signal(r.failed)
			return
		}
		r.land(id, true)
	}
}

// land ends the row's flight. A marked row that a read passed over since may have been replayed, and the replay's
// commit is spent, so it is read again. A failed row waits out the interval.
func (r *Relay) land(id string, marked bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.inflight[id]
	f.settled, f.failed = true, !marked
	f.lane.inflight--
	if marked && f.passedOver {
		signal(r.again)
	}
	if f.lane.full && f.lane.inflight <= laneSize/2 {
		f.lane.full, f.lane.reopened = false, true
		f.lane.stuck.Stop()
		signal(r.room)
	}
}

// warnStuck names the handler a topic waits on, which nothing else would show: a handler that hangs fails nothing.
func (r *Relay) warnStuck(topic string) {
	r.log.Warn("events of one topic are held back, its handler is slow or hangs", "topic", topic, "handlers", r.behind(topic), "waiting", laneSize, "for", stuckAfter)
}

// signal asks Run to read again; one request already waiting covers this one.
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
