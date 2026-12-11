package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

const (
	// relayInterval is the fallback for a retry whose wait has passed; a commit to the queue wakes the relay sooner.
	relayInterval = 5 * time.Second
	// relayBatch is how many destinations one pass sends to at once, each its oldest due send.
	relayBatch       = 50
	sendBackoffFirst = 30 * time.Second
	sendBackoffMax   = 10 * time.Minute
)

// RunDestinationRelay sends the destination queue at start, after every commit that wakes it, and every few seconds
// for the retries whose time has come, until ctx is cancelled (ADR 0227). A failed pass is logged and the next one
// tries again; a send never runs on the event bus, so a destination that hangs holds only its own queue.
func (s *NotificationService) RunDestinationRelay(ctx context.Context, wake func() <-chan struct{}, log *slog.Logger) {
	if s.dest == nil {
		return
	}
	s.dest.sends.mu.Lock()
	s.dest.sends.log = log
	s.dest.sends.mu.Unlock()
	ticker := time.NewTicker(relayInterval)
	defer ticker.Stop()
	for {
		committed := wake()
		if err := s.FlushDestinations(ctx, s.now()); err != nil {
			log.Warn("notification destination relay", "error", err)
		}
		select {
		case <-ctx.Done():
			s.WaitDestinationSends()
			return
		case <-ticker.C:
		case <-committed:
		}
	}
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
			if err := s.attempt(ctx, row, now.UTC()); err != nil {
				q.log.Warn("notification destination send", "destination_id", row.DestinationID, "error", err)
			}
			q.mu.Lock()
			delete(q.inflight, row.DestinationID)
			q.mu.Unlock()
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
	if row.SubjectType != "" && !s.canOpen(ctx, notice{subjectType: row.SubjectType, subjectID: row.SubjectID, workspaceID: d.WorkspaceID, projectID: row.ProjectID}, d.OwnerID) {
		row.Status, row.Error = DeliverySkipped, "its owner can no longer read this"
		return s.dest.repo.RecordAttempt(ctx, row, d.Failures, false, destinationChanged(d, false))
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
