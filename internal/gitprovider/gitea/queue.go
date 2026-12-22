package gitea

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"runtime/debug"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

const (
	firstRetry = 5 * time.Second
	lastRetry  = 10 * time.Minute
	// maxAttempts is some 50 minutes of a host that is down, longer than one takes to restart or upgrade.
	maxAttempts = 10
	// goneAttempts is for what the host says is not there, such as a deleted pull request, which waiting rarely brings back.
	goneAttempts = 3
	// queueRetry is the wait after the queue itself could not be read.
	queueRetry = 30 * time.Second
	// idle waits for a commit alone.
	idle = time.Duration(math.MaxInt64)
)

// Run asks each host about its queued deliveries, one at a time per host and every host beside the others. It wakes for a
// commit to the queue, a host that is through with one, and the next attempt due.
func (t *Translator) Run(ctx context.Context, wake func() <-chan struct{}, log *slog.Logger) {
	busy, done := map[string]bool{}, make(chan string)
	for {
		committed := wake()
		wait := t.start(ctx, busy, done, log)
		due := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			due.Stop()
			return
		case host := <-done:
			delete(busy, host)
		case <-committed:
		case <-due.C:
		}
		due.Stop()
	}
}

// start gives each idle host its next delivery that is due, and returns how long until another one is.
func (t *Translator) start(ctx context.Context, busy map[string]bool, done chan<- string, log *slog.Logger) time.Duration {
	next, err := t.queue.Next(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.ErrorContext(ctx, "read the git host deliveries", "error", err)
		}
		return queueRetry
	}
	wait := idle
	for _, d := range next {
		if busy[d.Host] {
			continue
		}
		if left := d.NextAttempt.Sub(t.now()); left > 0 {
			wait = min(wait, left)
			continue
		}
		busy[d.Host] = true
		logging.Go(log, "git host delivery", func() {
			t.attempt(ctx, d, log)
			select {
			case done <- d.Host:
			case <-ctx.Done():
			}
		})
	}
	return wait
}

// attempt asks about one delivery and writes how it went. A write that fails leaves it as it was, to be asked about again.
func (t *Translator) attempt(ctx context.Context, d gitprovider.HostDelivery, log *slog.Logger) {
	payload, err := t.queue.Payload(ctx, d.EventID)
	if errors.Is(err, apperrors.ErrNotFound) {
		err = t.queue.Finish(ctx, d.EventID, nil)
	}
	if err == nil && payload != nil {
		err = t.settle(ctx, d, payload, t.safely(ctx, payload))
	}
	if err == nil || ctx.Err() != nil {
		return
	}
	log.ErrorContext(ctx, "keep a git host delivery", "host", d.Host, "id", d.EventID, "error", err)
	select {
	case <-ctx.Done():
	case <-time.After(queueRetry):
	}
}

// safely is ask with a panic as an error no attempt mends.
func (t *Translator) safely(ctx context.Context, payload []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logging.FromCtx(ctx).Error("git host delivery panicked", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = apperrors.Fatal(fmt.Errorf("panic: %v", r))
		}
	}()
	return t.ask(ctx, payload)
}

// settle takes an answered delivery out of the queue, puts one that failed back for later, and gives up on one that failed
// too often: it waits among the failed events, where Replay queues it again.
func (t *Translator) settle(ctx context.Context, d gitprovider.HostDelivery, payload []byte, failed error) error {
	if failed == nil {
		return t.queue.Finish(ctx, d.EventID, nil)
	}
	// A server that stops says nothing about the host.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	d.Attempts++
	if errors.Is(failed, apperrors.ErrFatal) || d.Attempts >= maxAttempts || (errors.Is(failed, apperrors.ErrNotFound) && d.Attempts >= goneAttempts) {
		return t.queue.Finish(ctx, d.EventID, &deadletter.DeadLetter{ID: d.EventID, Topic: gitprovider.TopicProviderEvent, Payload: payload, Error: failed.Error(), Attempts: d.Attempts})
	}
	d.NextAttempt = t.now().Add(retryIn(d.Attempts, failed))
	return t.queue.Postpone(ctx, d)
}

// retryIn is the wait after a delivery's nth failure, longer when the host asked for that.
func retryIn(attempts int, failed error) time.Duration {
	wait := firstRetry
	for range attempts - 1 {
		wait = min(3*wait, lastRetry)
	}
	var asked *apperrors.RetryAfterError
	if errors.As(failed, &asked) {
		wait = max(wait, asked.Wait)
	}
	return wait
}
