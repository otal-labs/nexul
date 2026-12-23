package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
)

// FanoutHandler turns every published event into signed deliveries for every subscribed install (ADR 0043), idempotently.
type FanoutHandler struct {
	service *Service
	now     func() time.Time
}

// NewFanoutHandler wires the fan-out consumer over the service.
func NewFanoutHandler(s *Service) *FanoutHandler {
	return &FanoutHandler{service: s, now: time.Now}
}

// deliveryEnvelope's delivery_id/timestamp let retries dedupe (ADR 0043).
type deliveryEnvelope struct {
	DeliveryID string          `json:"delivery_id"`
	EventID    string          `json:"event_id"`
	Topic      string          `json:"topic"`
	Timestamp  time.Time       `json:"timestamp"`
	Data       json.RawMessage `json:"data"`
}

// HandleEvent enqueues one delivery per active subscription on the event's topic whose install holds the topic's permission
// and whose installer may read the event; one that fails leaves the others theirs, and the event comes again for it.
func (f *FanoutHandler) HandleEvent(ctx context.Context, ev eventbus.Event) error {
	if eventbus.MembersOnly(ev.Payload) {
		return nil
	}
	subs, err := f.service.cfg.Subs.ListByTopic(ctx, ev.Topic)
	if err != nil {
		return fmt.Errorf("fanout: list subscriptions for %s: %w", ev.Topic, err)
	}
	var failed error
	for _, sub := range subs {
		failed = errors.Join(failed, f.enqueue(ctx, sub.InstallID, ev))
	}
	return failed
}

// enqueue builds one signed delivery for an install and writes it idempotently.
func (f *FanoutHandler) enqueue(ctx context.Context, installID string, ev eventbus.Event) error {
	install, err := f.service.cfg.Installs.GetByID(ctx, installID)
	if err != nil {
		return fmt.Errorf("fanout: get install %s: %w", installID, err)
	}
	if _, ok := f.service.hears(install, ev.Topic); !ok || install.refusal() != "" {
		return nil
	}
	shown, ok, err := f.service.shown(ctx, install, ev)
	if err == nil && !ok {
		return nil
	}
	if err != nil {
		// Release asks again before anything is sent.
		logging.FromCtx(ctx).Warn("a webhook delivery waits: what its installer may read could not be read", "install", installID, "topic", ev.Topic, "event_id", ev.ID, "error", err)
		shown = ev.Payload
	}
	now := f.now().UTC()
	delivery := &Delivery{
		ID:            ids.New(),
		InstallID:     install.ID,
		Topic:         ev.Topic,
		EventID:       ev.ID,
		URL:           install.WebhookURL,
		Status:        DeliveryPending,
		NextAttemptAt: now,
		CreatedAt:     now,
	}
	if err := delivery.carry(deliveryEnvelope{DeliveryID: ids.New(), EventID: ev.ID, Topic: ev.Topic, Timestamp: now}, shown, install.WebhookSecret); err != nil {
		return fmt.Errorf("fanout: %w", err)
	}
	if err := f.service.cfg.Deliveries.Create(ctx, delivery); err != nil {
		return fmt.Errorf("fanout: enqueue delivery: %w", err)
	}
	return nil
}

// redactEventPayload blanks deploy.requested's Env values (secrets), keeping keys; other topics pass through (R5).
func redactEventPayload(topic string, payload json.RawMessage) (json.RawMessage, error) {
	if topic != "deploy.requested" {
		return payload, nil
	}
	var m map[string]any
	if err := json.Unmarshal(payload, &m); err != nil {
		return nil, err
	}
	env, ok := m["env"].(map[string]any)
	if !ok {
		return payload, nil
	}
	redacted := make(map[string]any, len(env))
	for k := range env {
		redacted[k] = ""
	}
	m["env"] = redacted
	return json.Marshal(m)
}

// RelayConfig tunes the webhook delivery relay (ADR 0043); zero values get the documented defaults.
type RelayConfig struct {
	// Interval is how long the relay waits to read again after a failed pass. Default 5s.
	Interval time.Duration
	// BatchSize is the max deliveries fetched per poll; default 50.
	BatchSize int
	// MaxAttempts is the delivery attempt budget before a row is dead; default 8.
	MaxAttempts int
	// BackoffInitial / BackoffMax bound the exponential retry delay.
	BackoffInitial time.Duration
	BackoffMax     time.Duration
	// Logger for failed deliveries.
	Logger *slog.Logger
	// Wake returns a channel that closes at the next commit, which is when a delivery gets queued. Optional; nil
	// reads only at start and when a retry comes due.
	Wake func() <-chan struct{}
	// Release decides on each delivery as it is sent, Service.Release; nil sends every one as it was queued.
	Release func(ctx context.Context, d *Delivery) (refused string, err error)
	// Client posts the deliveries; nil is a NewDeliveryClient that reaches public addresses only.
	Client *http.Client
}

// deliveryTimeout bounds one delivery.
const deliveryTimeout = 15 * time.Second

// NewDeliveryClient dials only the addresses refuse names no rule for, checked at the address each dial connects to,
// through no proxy, and keeps a redirect as the answer: an install's webhook URL is whatever its installer typed, so a
// post to the server's own network or the cloud metadata service would be theirs to aim (ADR 0306).
func NewDeliveryClient(refuse func(netip.AddrPort) string) *http.Client {
	dial := netguard.OutboundDialer(deliveryTimeout, refuse)
	return &http.Client{
		Timeout: deliveryTimeout,
		// A connection kept from an earlier delivery would skip the dial's check, which must see the switch as it is now.
		Transport: &http.Transport{
			DialContext: dial.DialContext, Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: deliveryTimeout, ResponseHeaderTimeout: deliveryTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Relay sends due deliveries, POSTing at-least-once: marked delivered only after a 2xx, so a crash re-delivers (ADR 0043).
type Relay struct {
	store    DeliveryStore
	client   *http.Client
	interval time.Duration
	batch    int
	max      int
	backoff  *RelayBackoff
	wake     func() <-chan struct{}
	release  func(ctx context.Context, d *Delivery) (refused string, err error)
	log      *slog.Logger

	// sending are the workers under way, one per install in busy.
	sending sync.WaitGroup
	mu      sync.Mutex
	busy    map[string]bool
	// freed wakes Run when an install leaves busy, whose rows a pass left alone meanwhile.
	freed wake.Broadcast
}

// NewRelay wires a delivery relay over the store and cfg.Client, the guarded NewDeliveryClient unless a test sets one.
func NewRelay(store DeliveryStore, cfg RelayConfig) *Relay {
	if cfg.Interval <= 0 {
		cfg.Interval = 5 * time.Second
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 50
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 8
	}
	if cfg.BackoffInitial <= 0 {
		cfg.BackoffInitial = time.Second
	}
	if cfg.BackoffMax <= 0 {
		cfg.BackoffMax = 30 * time.Second
	}
	if cfg.Wake == nil {
		cfg.Wake = func() <-chan struct{} { return nil }
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Client == nil {
		cfg.Client = NewDeliveryClient(netguard.Outbound(func() bool { return false }))
	}
	return &Relay{
		store:    store,
		client:   cfg.Client,
		interval: cfg.Interval,
		batch:    cfg.BatchSize,
		max:      cfg.MaxAttempts,
		backoff:  NewRelayBackoff(cfg.BackoffInitial, cfg.BackoffMax, rand.New(rand.NewSource(time.Now().UnixNano()))),
		wake:     cfg.Wake,
		release:  cfg.Release,
		log:      cfg.Logger,
		busy:     map[string]bool{},
	}
}

// Run flushes the due queue at start, after every commit, and when the next retry comes due, until cancelled, so an
// idle relay reads nothing; a failed pass is logged and tried again after the interval, never dropping a row.
func (r *Relay) Run(ctx context.Context) error {
	defer r.sending.Wait()
	for {
		committed, freed := r.wake(), r.freed.Next()
		wait, err := r.pass(ctx)
		if err != nil {
			r.log.Error("webhook relay flush", "err", err)
		}
		if !sleep(ctx, wait, committed, freed) {
			return nil
		}
	}
}

// sleep is wake.Sleep over two channels.
func sleep(ctx context.Context, wait time.Duration, committed, freed <-chan struct{}) bool {
	var due <-chan time.Time
	if wait >= 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		due = timer.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-due:
	case <-committed:
	case <-freed:
	}
	return true
}

// pass hands what is due to its installs' workers and returns how long until the next retry comes due, -1 when none
// waits. The rows of a busy install are its worker's end to look for.
func (r *Relay) pass(ctx context.Context) (time.Duration, error) {
	if err := r.flush(ctx); err != nil {
		return r.interval, err
	}
	next, ok, err := r.store.NextAttempt(ctx, r.busyInstalls())
	if err != nil {
		return r.interval, fmt.Errorf("webhook next attempt: %w", err)
	}
	if !ok {
		return -1, nil
	}
	if wait := time.Until(next); wait > 0 {
		return wait, nil
	}
	return r.interval, nil
}

// flush starts a worker for each install with due rows that has none, so a receiver that never answers holds up its own
// deliveries and nobody else's. A full batch may be one install's backlog, so it reads again without those.
func (r *Relay) flush(ctx context.Context) error {
	for ctx.Err() == nil {
		due, err := r.store.Due(ctx, r.batch, time.Now().Unix(), r.busyInstalls())
		if err != nil {
			return fmt.Errorf("webhook due batch: %w", err)
		}
		byInstall := map[string][]*Delivery{}
		for _, d := range due {
			byInstall[d.InstallID] = append(byInstall[d.InstallID], d)
		}
		for install, rows := range byInstall {
			r.start(ctx, install, rows)
		}
		if len(due) < r.batch {
			break
		}
	}
	return nil
}

func (r *Relay) busyInstalls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Collect(maps.Keys(r.busy))
}

// start sends an install's rows in order, one at a time. After a mark that failed it keeps the install busy for the
// interval: its row is still due, and would be posted again at once.
func (r *Relay) start(ctx context.Context, install string, rows []*Delivery) {
	r.mu.Lock()
	r.busy[install] = true
	r.mu.Unlock()
	r.sending.Add(1)
	logging.Go(r.log, "webhook deliveries", func() {
		defer r.sending.Done()
		defer func() {
			r.mu.Lock()
			delete(r.busy, install)
			r.mu.Unlock()
			r.freed.Notify()
		}()
		unmarked := false
		for _, d := range rows {
			if ctx.Err() != nil {
				return
			}
			if err := r.deliver(ctx, d); err != nil {
				r.log.Error("webhook relay mark", "delivery", d.ID, "install", d.InstallID, "err", err)
				unmarked = true
			}
		}
		if unmarked {
			wake.Sleep(ctx, r.interval, nil)
		}
	})
}

// released reports whether d may be sent now: a refused one is given up, and one nothing could be decided about waits
// without using up an attempt, so a database that is away costs no delivery. err is a mark that failed.
func (r *Relay) released(ctx context.Context, d *Delivery) (ok bool, err error) {
	if r.release == nil {
		return true, nil
	}
	refused, err := r.release(ctx, d)
	if err != nil {
		r.log.Error("webhook delivery waits", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "err", err)
		return false, r.store.MarkFailed(ctx, d.ID, d.Attempts, time.Now().Add(r.backoff.max).Unix(), "waits: the server could not read whether it may be sent")
	}
	if refused == "" {
		return true, nil
	}
	return false, r.store.MarkDead(ctx, d.ID, refused)
}

// deliver POSTs one signed delivery and advances its state; its error is a mark that failed, which leaves the row due.
func (r *Relay) deliver(ctx context.Context, d *Delivery) error {
	if ok, err := r.released(ctx, d); !ok {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Payload))
	if err != nil {
		return r.recordFailure(ctx, d, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(webhooksig.Header, d.Signature)
	req.Header.Set("X-Nexul-Delivery-Id", d.ID)

	resp, err := r.client.Do(req)
	if errors.Is(err, netguard.ErrRefused) {
		return r.refuse(ctx, d, err)
	}
	if err != nil {
		return r.recordFailure(ctx, d, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			r.log.Debug("webhook relay close response body", "delivery", d.ID, "err", cerr)
		}
	}()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return r.store.MarkDelivered(ctx, d.ID, time.Now().Unix())
	}
	return r.recordFailure(ctx, d, fmt.Errorf("webhook returned %d", resp.StatusCode))
}

// refuse dead-letters a delivery whose address the outbound rule refuses, naming the rule: trying again reaches the
// same address, so it is never retried.
func (r *Relay) refuse(ctx context.Context, d *Delivery, cause error) error {
	r.log.Warn("webhook delivery refused", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "cause", cause)
	return r.store.MarkDead(ctx, d.ID, "refused: the address is "+netguard.RuleOf(cause))
}

// recordFailure advances a delivery one retry step, or dead-letters it after
// the attempt budget is exhausted.
func (r *Relay) recordFailure(ctx context.Context, d *Delivery, cause error) error {
	attempts := d.Attempts + 1
	if attempts >= r.max {
		r.log.Warn("webhook delivery dead", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "attempts", attempts, "cause", cause)
		return r.store.MarkDead(ctx, d.ID, cause.Error())
	}
	next := time.Now().Add(r.backoff.Delay(attempts)).Unix()
	r.log.Warn("webhook delivery failed", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "attempts", attempts, "next", next, "cause", cause)
	return r.store.MarkFailed(ctx, d.ID, attempts, next, cause.Error())
}

// RelayBackoff computes exponential retry delays with jitter: min(max, initial*2^n) + jitter in [0, delay/2].
type RelayBackoff struct {
	initial time.Duration
	max     time.Duration
	// mu guards rng, which the installs' workers share.
	mu  sync.Mutex
	rng *rand.Rand
}

// NewRelayBackoff wires a backoff with an injectable rng for deterministic tests.
func NewRelayBackoff(initial, max time.Duration, rng *rand.Rand) *RelayBackoff {
	return &RelayBackoff{initial: initial, max: max, rng: rng}
}

// Delay returns the wait after attempt n failures (attempt is 1-based).
func (b *RelayBackoff) Delay(attempt int) time.Duration {
	d := b.initial
	for i := 1; i < attempt && d < b.max; i++ {
		d *= 2
	}
	if d > b.max {
		d = b.max
	}
	if d <= 0 || b.rng == nil {
		return d
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return d + time.Duration(b.rng.Int63n(int64(d/2)))
}
