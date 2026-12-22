package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net/http"
	"net/netip"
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

// HandleEvent enqueues one delivery per active subscription on the event's topic whose installer may read the event; one
// that fails leaves the others theirs, and the event comes again for it.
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
	if install.refusal() != "" {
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
	}
}

// Run flushes the due queue at start, after every commit, and when the next retry comes due, until cancelled, so an
// idle relay reads nothing; a failed pass is logged and tried again after the interval, never dropping a row.
func (r *Relay) Run(ctx context.Context) error {
	for {
		committed := r.wake()
		wait, err := r.pass(ctx)
		if err != nil {
			r.log.Error("webhook relay flush", "err", err)
		}
		if !wake.Sleep(ctx, wait, committed) {
			return nil
		}
	}
}

// pass delivers what is due and returns how long until the next retry comes due, -1 when none waits. A row still due
// after the pass had its mark fail, so it waits the interval instead of spinning.
func (r *Relay) pass(ctx context.Context) (time.Duration, error) {
	if err := r.flush(ctx); err != nil {
		return r.interval, err
	}
	next, ok, err := r.store.NextAttempt(ctx)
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

// flush delivers every due row in one batch.
func (r *Relay) flush(ctx context.Context) error {
	due, err := r.store.Due(ctx, r.batch, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("webhook due batch: %w", err)
	}
	for _, d := range due {
		r.deliver(ctx, d)
	}
	return nil
}

// released reports whether d may be sent now: a refused one is given up, and one nothing could be decided about waits
// without using up an attempt, so a database that is away costs no delivery.
func (r *Relay) released(ctx context.Context, d *Delivery) bool {
	if r.release == nil {
		return true
	}
	refused, err := r.release(ctx, d)
	if err != nil {
		r.log.Error("webhook delivery waits", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "err", err)
		if err := r.store.MarkFailed(ctx, d.ID, d.Attempts, time.Now().Add(r.backoff.max).Unix(), "waits: the server could not read whether it may be sent"); err != nil {
			r.log.Error("webhook relay mark failed", "delivery", d.ID, "err", err)
		}
		return false
	}
	if refused == "" {
		return true
	}
	if err := r.store.MarkDead(ctx, d.ID, refused); err != nil {
		r.log.Error("webhook relay mark dead", "delivery", d.ID, "err", err)
	}
	return false
}

// deliver POSTs one signed delivery and advances its state.
func (r *Relay) deliver(ctx context.Context, d *Delivery) {
	if !r.released(ctx, d) {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Payload))
	if err != nil {
		r.log.Error("webhook relay build request", "delivery", d.ID, "install", d.InstallID, "err", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(webhooksig.Header, d.Signature)
	req.Header.Set("X-Nexul-Delivery-Id", d.ID)

	resp, err := r.client.Do(req)
	if errors.Is(err, netguard.ErrRefused) {
		r.refuse(ctx, d, err)
		return
	}
	if err != nil {
		r.recordFailure(ctx, d, err)
		return
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			r.log.Debug("webhook relay close response body", "delivery", d.ID, "err", cerr)
		}
	}()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := r.store.MarkDelivered(ctx, d.ID, time.Now().Unix()); err != nil {
			r.log.Error("webhook relay mark delivered", "delivery", d.ID, "err", err)
		}
		return
	}
	r.recordFailure(ctx, d, fmt.Errorf("webhook returned %d", resp.StatusCode))
}

// refuse dead-letters a delivery whose address the outbound rule refuses, naming the rule: trying again reaches the
// same address, so it is never retried.
func (r *Relay) refuse(ctx context.Context, d *Delivery, cause error) {
	if err := r.store.MarkDead(ctx, d.ID, "refused: the address is "+netguard.RuleOf(cause)); err != nil {
		r.log.Error("webhook relay mark dead", "delivery", d.ID, "err", err)
	}
	r.log.Warn("webhook delivery refused", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "cause", cause)
}

// recordFailure advances a delivery one retry step, or dead-letters it after
// the attempt budget is exhausted.
func (r *Relay) recordFailure(ctx context.Context, d *Delivery, cause error) {
	attempts := d.Attempts + 1
	if attempts >= r.max {
		if err := r.store.MarkDead(ctx, d.ID, cause.Error()); err != nil {
			r.log.Error("webhook relay mark dead", "delivery", d.ID, "err", err)
		}
		r.log.Warn("webhook delivery dead", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "attempts", attempts, "cause", cause)
		return
	}
	next := time.Now().Add(r.backoff.Delay(attempts)).Unix()
	if err := r.store.MarkFailed(ctx, d.ID, attempts, next, cause.Error()); err != nil {
		r.log.Error("webhook relay mark failed", "delivery", d.ID, "err", err)
	}
	r.log.Warn("webhook delivery failed", "delivery", d.ID, "install", d.InstallID, "topic", d.Topic, "attempts", attempts, "next", next, "cause", cause)
}

// RelayBackoff computes exponential retry delays with jitter: min(max, initial*2^n) + jitter in [0, delay/2].
type RelayBackoff struct {
	initial time.Duration
	max     time.Duration
	rng     *rand.Rand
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
	return d + time.Duration(b.rng.Int63n(int64(d/2)))
}
