package auditlog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	relayBatch = 50
	// relayInterval is how long the relay waits to read again after a failed pass.
	relayInterval    = 5 * time.Second
	relayMaxAttempts = 8
	backoffFirst     = time.Second
	backoffMax       = 30 * time.Second
)

// Relay sends the stream's queue to its destination, shaped like the webhook relay (ADR 0190): a row is marked
// delivered only after a 2xx, so a crash sends it again and a receiver dedupes on its id.
type Relay struct {
	svc  *Service
	wake func() <-chan struct{}
	log  *slog.Logger
}

// NewRelay wires the relay; wake returns a channel the next commit that queues or changes something closes.
func (s *Service) NewRelay(wake func() <-chan struct{}, log *slog.Logger) *Relay {
	if wake == nil {
		wake = func() <-chan struct{} { return nil }
	}
	return &Relay{svc: s, wake: wake, log: log}
}

// Run sends what is due at start, after every commit that wakes it, and when the next retry comes due, until ctx is
// cancelled, so an idle relay reads nothing; a failed pass is logged and tried again after relayInterval.
func (r *Relay) Run(ctx context.Context) {
	for {
		committed := r.wake()
		wait, err := r.pass(ctx)
		if err != nil {
			r.log.Warn("audit stream relay", "error", err)
		}
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// pass sends what is due and returns how long until the next retry comes due, -1 when none waits or the stream is
// off, which only a commit turns on. A row still due after the pass had its mark fail, so it waits the interval.
func (r *Relay) pass(ctx context.Context) (time.Duration, error) {
	on, err := r.flush(ctx)
	if err != nil {
		return relayInterval, err
	}
	if !on {
		return -1, nil
	}
	next, ok, err := r.svc.cfg.Queue.NextAttempt(ctx)
	if err != nil {
		return relayInterval, fmt.Errorf("read the next audit delivery: %w", err)
	}
	if !ok {
		return -1, nil
	}
	if wait := next.Sub(r.svc.cfg.Now()); wait > 0 {
		return wait, nil
	}
	return relayInterval, nil
}

// flush sends one batch of due rows, oldest first, while the stream is on, has a destination and the key unlocks
// audit, and says whether it was; otherwise the rows stay queued. A failed key read is an error, not off, so it retries.
func (r *Relay) flush(ctx context.Context) (bool, error) {
	st, err := r.svc.cfg.Repo.Get(ctx)
	if err != nil {
		return false, fmt.Errorf("read audit stream settings: %w", err)
	}
	if !st.StreamEnabled || st.StreamURL == "" {
		return false, nil
	}
	unlocked, err := r.svc.cfg.Licenses.Unlocks(ctx, license.FeatureAudit)
	if err != nil {
		return false, fmt.Errorf("read license key: %w", err)
	}
	if !unlocked {
		return false, nil
	}
	due, err := r.svc.cfg.Queue.Due(ctx, relayBatch, r.svc.cfg.Now())
	if err != nil {
		return true, fmt.Errorf("read due audit deliveries: %w", err)
	}
	for _, row := range due {
		if ctx.Err() != nil {
			return true, nil
		}
		r.deliver(ctx, st, row)
	}
	return true, nil
}

func (r *Relay) deliver(ctx context.Context, st Settings, row Pending) {
	_, err := r.svc.send(ctx, st, row)
	if err == nil {
		if err := r.svc.cfg.Queue.MarkDelivered(ctx, row.ID, r.svc.cfg.Now()); err != nil {
			r.log.Error("mark audit delivery sent", "audit_id", row.ID, "error", err)
		}
		return
	}
	attempts := row.Attempts + 1
	if attempts >= relayMaxAttempts || errors.Is(err, netguard.ErrRefused) {
		r.log.Warn("audit delivery dead", "audit_id", row.ID, "attempts", attempts, "error", err)
		if err := r.svc.cfg.Queue.MarkDead(ctx, row.ID, attempts, err.Error()); err != nil {
			r.log.Error("mark audit delivery dead", "audit_id", row.ID, "error", err)
		}
		return
	}
	next := r.svc.cfg.Now().Add(backoff(attempts))
	if err := r.svc.cfg.Queue.MarkFailed(ctx, row.ID, attempts, next, err.Error()); err != nil {
		r.log.Error("mark audit delivery failed", "audit_id", row.ID, "error", err)
	}
}

// backoff is the wait after the nth failed attempt: 1 second, doubling, at most 30.
func backoff(attempts int) time.Duration {
	d := backoffFirst
	for i := 1; i < attempts && d < backoffMax; i++ {
		d *= 2
	}
	return min(d, backoffMax)
}
