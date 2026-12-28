package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// relayInterval is how long the relay waits to read again after a failed pass.
	relayInterval = 5 * time.Second
	// relayBatch is how many destinations one pass sends to at once, each its oldest due send.
	relayBatch       = 50
	sendBackoffFirst = 30 * time.Second
	sendBackoffMax   = 10 * time.Minute
)

// RunDestinationRelay sends the destination queue at start, after every commit that wakes it, and when the next retry
// comes due, until ctx is cancelled (ADR 0227), so an idle relay reads nothing. A failed pass is logged and tried again
// after relayInterval; a send never runs on the event bus, so a destination that hangs holds only its own queue.
func (s *NotificationService) RunDestinationRelay(ctx context.Context, commits func() <-chan struct{}, log *slog.Logger) {
	if s.dest == nil {
		return
	}
	s.dest.sends.mu.Lock()
	s.dest.sends.log = log
	s.dest.sends.mu.Unlock()
	for {
		committed := commits()
		wait, err := s.destinationPass(ctx)
		if err != nil {
			log.Warn("notification destination relay", "error", err)
		}
		if !wake.Sleep(ctx, wait, committed) {
			s.WaitDestinationSends()
			return
		}
	}
}

// destinationPass starts what is due and returns how long until the next retry comes due, -1 when none waits. A send
// still due after the pass is in flight, whose outcome commits, or failed to record, so it waits the interval.
func (s *NotificationService) destinationPass(ctx context.Context) (time.Duration, error) {
	now := s.now()
	if err := s.FlushDestinations(ctx, now); err != nil {
		return relayInterval, err
	}
	next, ok, err := s.dest.repo.NextAttempt(ctx)
	if err != nil {
		return relayInterval, fmt.Errorf("read the next destination send: %w", err)
	}
	if !ok {
		return -1, nil
	}
	if wait := next.Sub(now); wait > 0 {
		return wait, nil
	}
	return relayInterval, nil
}

// sends tracks the sends in flight, one per destination at most, so a pass never waits on one that hangs.
type sends struct {
	mu       sync.Mutex
	inflight map[string]bool
	wg       sync.WaitGroup
	log      *slog.Logger
}

// FlushDestinations starts each destination's oldest send that is due by now, unless one of its sends is still in flight,
// and returns without waiting: one destination's sends go out in order, and each outcome commits, which wakes the next
// pass.
func (s *NotificationService) FlushDestinations(ctx context.Context, now time.Time) error {
	due, err := s.dest.repo.DueDeliveries(ctx, now.UTC(), relayBatch)
	if err != nil {
		return err
	}
	q := &s.dest.sends
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, row := range due {
		if q.inflight[row.DestinationID] {
			continue
		}
		q.inflight[row.DestinationID] = true
		q.wg.Go(func() {
			defer logging.Recover(q.log, "destination delivery")
			defer func() {
				q.mu.Lock()
				defer q.mu.Unlock()
				delete(q.inflight, row.DestinationID)
			}()
			if err := s.attempt(ctx, row, now.UTC()); err != nil {
				q.log.Warn("notification destination send", "destination_id", row.DestinationID, "error", err)
			}
		})
	}
	return nil
}

// WaitDestinationSends returns once every send FlushDestinations started has been recorded.
func (s *NotificationService) WaitDestinationSends() {
	s.dest.sends.wg.Wait()
}

// attempt sends one row and records how it went: sent resets the destination's failures, a failure waits out a
// backoff, and the SendAttempts-th failure gives the send up; DisableAfter sends given up in a row switch the
// destination off and tell its owner. The owner's access is asked again here, since the URL, the owner or their
// access may have changed since the row was queued.
func (s *NotificationService) attempt(ctx context.Context, row *Delivery, now time.Time) error {
	d, err := s.dest.repo.GetDestination(ctx, row.DestinationID)
	if err != nil {
		return fmt.Errorf("read destination %s: %w", row.DestinationID, err)
	}
	checked, unread := permissions.WithUnread(ctx)
	opens := row.SubjectType == "" || s.canOpen(checked, notice{subjectType: row.SubjectType, subjectID: row.SubjectID, workspaceID: d.WorkspaceID, projectID: row.ProjectID}, d.OwnerID)
	if err := unread(); err != nil {
		return fmt.Errorf("read what the owner of destination %s may open: %w", d.ID, err)
	}
	if !opens {
		row.Status, row.Error = DeliverySkipped, "its owner can no longer read this"
		return s.dest.repo.RecordAttempt(ctx, row, d.Failures, false, destinationChanged(d, false))
	}
	// Switched off since the row was read as due, by a person or with its owner's account; that write skipped the row.
	if !d.Enabled {
		return nil
	}
	status, sendErr := s.post(ctx, d, row)
	if sendErr != nil && ctx.Err() != nil {
		return nil // cut off by shutdown: the row stays pending for the next start
	}
	// A send that went out is recorded even while shutting down, since Slack and Discord cannot dedupe a repeat.
	ctx = context.WithoutCancel(ctx)
	row.Attempts++
	row.HTTPStatus = status
	failures := d.Failures
	switch {
	case sendErr == nil:
		row.Status, row.Error, failures = DeliverySent, "", 0
	case errors.As(sendErr, new(*refusedTarget)):
		row.Status, row.Error = DeliveryFailed, sendErr.Error()
		failures++
	case row.Attempts < SendAttempts:
		row.Error, row.NextAttemptAt = sendErr.Error(), now.Add(sendBackoff(row.Attempts))
	default:
		row.Status, row.Error = DeliveryFailed, sendErr.Error()
		failures++
	}
	off := failures >= DisableAfter
	if err := s.dest.repo.RecordAttempt(ctx, row, failures, off, destinationChanged(d, false)); err != nil {
		return err
	}
	if !off {
		return nil
	}
	n := notice{subjectType: SubjectDestination, subjectID: d.ID, workspaceID: d.WorkspaceID,
		subjectTitle: fmt.Sprintf("%s was switched off after %d sends failed in a row", d.Name, DisableAfter)}
	return s.fanOutByUserID(ctx, "destination-off:"+row.ID, n, KindDestinationOff, []string{d.OwnerID})
}

// sendBackoff is the wait after the nth failed attempt: 30 seconds, doubling, at most 10 minutes.
func sendBackoff(attempts int) time.Duration {
	d := sendBackoffFirst
	for i := 1; i < attempts && d < sendBackoffMax; i++ {
		d *= 2
	}
	return min(d, sendBackoffMax)
}

// CleanupDestinationSends drops finished sends, and with them their receipts, past DeliveryRetention.
func (s *NotificationService) CleanupDestinationSends(ctx context.Context) (int64, error) {
	if s.dest == nil {
		return 0, nil
	}
	return s.dest.repo.DeleteFinishedBefore(ctx, s.now().Add(-DeliveryRetention))
}
