package plays

import (
	"context"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

const (
	// QuestionReminder is how long a run waits on its question before its starter is reminded, once (ADR 0256).
	QuestionReminder = time.Hour
	// QuestionLimit is how long a question waits before its run ends stopped, so a run never waits forever.
	QuestionLimit = 24 * time.Hour
)

// unansweredReason is the run's last error once its question ran out of time.
const unansweredReason = "stopped after a day with no answer to its question"

// kickQuestions wakes the question loop for a newly asked question; one buffered kick covers any number.
func (r *Runner) kickQuestions() {
	select {
	case r.questionKick <- struct{}{}:
	default:
	}
}

// RunQuestions reminds the starter of a question unanswered for an hour and stops its run after a day, and reminds them of a
// computer an answered run has waited an hour for, sleeping until the next deadline or a new question, until ctx ends.
func (r *Runner) RunQuestions(ctx context.Context) {
	for {
		wait, err := r.chaseQuestions(ctx)
		if err != nil {
			r.log.Error("plays: chase unanswered questions", "error", err)
			wait = queueRetry
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-r.questionKick:
			timer.Stop()
		}
	}
}

// chaseQuestions reminds or stops each waiting run whose deadline has come and says how long until the next one.
func (r *Runner) chaseQuestions(ctx context.Context) (time.Duration, error) {
	waiting, err := r.trails.ListWaitingQuestions(ctx)
	if err != nil {
		return 0, fmt.Errorf("list waiting questions: %w", err)
	}
	now := r.now().UTC()
	next := now.Add(QuestionLimit)
	for _, w := range waiting {
		stopAt, remindAt := w.AskedAt.Add(QuestionLimit), w.AskedAt.Add(QuestionReminder)
		// Whoever answered has done their part, so that run waits on; right after a boot its computer may only be reconnecting.
		if w.WaitsFor != "" {
			stopAt, remindAt = next, maxTime(remindAt, r.booted.Add(heldRetry))
		}
		if !now.Before(stopAt) {
			r.stopUnanswered(ctx, w.TrailID)
			continue
		}
		next = minTime(next, stopAt)
		if w.Reminded {
			continue
		}
		if now.Before(remindAt) {
			next = minTime(next, remindAt)
			continue
		}
		if err := r.remindQuestion(ctx, w, now); err != nil {
			return 0, err
		}
	}
	return max(next.Sub(now), 0), nil
}

// remindQuestion tells the starter again that the run waits on them, through every channel the question first took.
func (r *Runner) remindQuestion(ctx context.Context, w WaitingQuestion, now time.Time) error {
	trail, err := r.trails.GetTrail(ctx, w.TrailID)
	if err != nil {
		return fmt.Errorf("get waiting trail %s: %w", w.TrailID, err)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRunWaiting, Payload: RunWaitingEvent{
		RunRef: runRef(trail, r.targetTitleAs(ctx, trail)), Reminder: true, WaitsFor: w.WaitsFor,
	}}
	if _, err := r.trails.MarkQuestionReminded(ctx, w.TrailID, w.AskedAt, now, evt); err != nil {
		return fmt.Errorf("remind the starter of trail %s: %w", w.TrailID, err)
	}
	return nil
}

// stopUnanswered ends a run whose question ran out of time; one already moved on is left alone.
func (r *Runner) stopUnanswered(ctx context.Context, trailID string) {
	trail, err := r.trails.GetTrail(ctx, trailID)
	if err != nil {
		r.log.Warn("plays: read a run whose question ran out of time", "trail", trailID, "error", err)
		return
	}
	if trail.State != TrailWaiting {
		return
	}
	// No one asks: the run's own starter reads its target, as a boot resume does.
	ctx = identity.WithActor(ctx, identity.Actor{ID: trail.StarterID})
	if _, err := r.stopRun(ctx, trail, unansweredReason); err != nil && !errors.Is(err, apperrs.ErrConflict) {
		r.log.Warn("plays: stop a run whose question ran out of time", "trail", trailID, "error", err)
	}
}

// targetTitleAs reads the target's title as the run's starter; empty when it can't be read, which names it by id.
func (r *Runner) targetTitleAs(ctx context.Context, trail *Trail) string {
	tgt, err := r.readTarget(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), trail.TargetType, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: read a waiting run's target", "trail", trail.ID, "error", err)
	}
	return tgt.title
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
