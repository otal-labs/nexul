package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// reviewReminderRetry is how soon a pass that failed runs again.
	reviewReminderRetry = 5 * time.Minute
	// reviewReminderIdle is the wait while the reminder is off; turning it on is a commit that wakes the loop sooner.
	reviewReminderIdle = 7 * 24 * time.Hour
)

var errReviewOnOwnDevice = fmt.Errorf("%w: a person signs off an access review and sets its reminder from their own browser session, not with a token", apperrs.ErrForbidden)

// AccessReviewSignOff is one finished access review: who signed it off and when.
type AccessReviewSignOff struct {
	ID          string            `json:"id"`
	SignedOffBy AccessReviewMaker `json:"signed_off_by"`
	SignedOffAt time.Time         `json:"signed_off_at"`
}

// AccessReviewSignOffStore keeps the sign-offs, which are never edited, and the monthly reminder's switch.
type AccessReviewSignOffStore interface {
	AddAccessReviewSignOff(ctx context.Context, id, userID string, at time.Time, ev eventbus.OutboxEvent) error
	AccessReviewSignOffs(ctx context.Context, w paging.Window) ([]AccessReviewSignOff, int, error)
	// AccessReviewReminder is the start of the last month reminded of, and whether the reminder is on.
	AccessReviewReminder(ctx context.Context) (sentThrough time.Time, on bool, err error)
	// SetAccessReviewReminder turns it on, reminding of the months after from, or off, and writes ev in the same transaction.
	SetAccessReviewReminder(ctx context.Context, on bool, from time.Time, ev eventbus.OutboxEvent) error
	// RemindAccessReview marks month reminded of and writes ev with it, or neither when it already was or the reminder is off.
	RemindAccessReview(ctx context.Context, month time.Time, ev eventbus.OutboxEvent) error
}

// SignOffAccessReview records that the instance Owner on this device finished an access review now.
func (s *Service) SignOffAccessReview(own identity.OwnDevice) error {
	ctx := own.Context()
	if err := s.requireReviewOwner(ctx, identity.ActorID(ctx)); err != nil {
		return err
	}
	id, userID := ids.New(), identity.ActorID(ctx)
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAccessReviewSignedOff, Payload: AccessReviewSignedOffEvent{SignOffID: id, UserID: userID}}
	return s.cfg.ReviewSignOffs.AddAccessReviewSignOff(ctx, id, userID, s.cfg.Now(), ev)
}

// AccessReviewSignOffs pages the sign-offs, newest first, to the instance Owner.
func (s *Service) AccessReviewSignOffs(ctx context.Context, actorID string, w paging.Window) ([]AccessReviewSignOff, int, error) {
	if err := s.requireReviewOwner(ctx, actorID); err != nil {
		return nil, 0, err
	}
	return s.cfg.ReviewSignOffs.AccessReviewSignOffs(ctx, w.Clamped())
}

// AccessReviewReminderOn reports to the instance Owner whether Owners are reminded each month.
func (s *Service) AccessReviewReminderOn(ctx context.Context, actorID string) (bool, error) {
	if err := s.requireReviewOwner(ctx, actorID); err != nil {
		return false, err
	}
	_, on, err := s.cfg.ReviewSignOffs.AccessReviewReminder(ctx)
	return on, err
}

// SetAccessReviewReminder turns the monthly reminder to every instance Owner on or off; the first is due next month.
func (s *Service) SetAccessReviewReminder(own identity.OwnDevice, on bool) error {
	ctx := own.Context()
	if err := s.requireReviewOwner(ctx, identity.ActorID(ctx)); err != nil {
		return err
	}
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAccessReviewReminderChanged, Payload: AccessReviewReminderChangedEvent{On: on}}
	return s.cfg.ReviewSignOffs.SetAccessReviewReminder(ctx, on, monthStart(s.cfg.Now()), ev)
}

func (s *Service) requireReviewOwner(ctx context.Context, actorID string) error {
	owner, err := s.isInstanceOwner(ctx, actorID)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("%w: only the instance Owner signs off access reviews", apperrs.ErrForbidden)
	}
	if s.cfg.ReviewSignOffs == nil {
		return errors.New("no access review sign-off store wired")
	}
	return nil
}

// RunAccessReviewReminderLoop announces each month's review as due, sleeping until the next month starts or a commit
// turns the reminder on, until ctx ends.
func (s *Service) RunAccessReviewReminderLoop(ctx context.Context, commits func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := commits()
		wait, err := s.RemindAccessReview(ctx)
		if err != nil {
			logger.Error("remind of the access review", "error", err)
			wait = reviewReminderRetry
		}
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// RemindAccessReview announces this month's review when the reminder is on and has not yet, and returns how long until
// the next month starts. A server that was down for months announces only the current one.
func (s *Service) RemindAccessReview(ctx context.Context) (time.Duration, error) {
	if s.cfg.ReviewSignOffs == nil {
		return reviewReminderIdle, nil
	}
	sentThrough, on, err := s.cfg.ReviewSignOffs.AccessReviewReminder(ctx)
	if err != nil {
		return 0, err
	}
	if !on {
		return reviewReminderIdle, nil
	}
	now := s.cfg.Now()
	month := monthStart(now)
	if month.After(sentThrough) {
		ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAccessReviewDue, Payload: AccessReviewDueEvent{Month: month.Format("2006-01")}}
		if err := s.cfg.ReviewSignOffs.RemindAccessReview(ctx, month, ev); err != nil {
			return 0, err
		}
	}
	return month.AddDate(0, 1, 0).Sub(now), nil
}

func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
