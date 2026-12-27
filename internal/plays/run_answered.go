package plays

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// A run stopped on a question lets go of what it shares with other auto plays (ADR 0179), so another run may be using it
// when the answer comes. The run then keeps waiting with its answer on it, and the queue lets it go on once that is free.

// errNotWaiting refuses an answer to a run that asks nothing.
var errNotWaiting = fmt.Errorf("%w: the run is not waiting for an answer", apperrs.ErrConflict)

// errBeingStopped refuses an answer to a run whose Stop the harness has yet to confirm.
var errBeingStopped = fmt.Errorf("%w: the run is being stopped", apperrs.ErrConflict)

// errAsksOther refuses an answer to a question the run has moved on from, so it never reads as the answer to the next one.
var errAsksOther = fmt.Errorf("%w: the agent is asking something else by now, so this answer was not sent; answer the question the run shows now", apperrs.ErrConflict)

// errAnsweredAlready refuses a second answer, whether the first waits its turn or the agent has it.
var errAnsweredAlready = fmt.Errorf("%w: the question is answered already, so this answer was not sent", apperrs.ErrConflict)

// trailLock is checkLock for the lock the trail's run was queued under, and that lock; "" when it shares nothing.
func (r *Runner) trailLock(ctx context.Context, trailID string) (free func(), held bool, lockKey string, err error) {
	if r.queue == nil {
		return func() {}, false, "", nil
	}
	itemID, lockKey, err := r.queue.LockOfTrail(ctx, trailID)
	if err != nil {
		return nil, false, "", err
	}
	free, held, err = r.checkLock(ctx, itemID, lockKey)
	return free, held, lockKey, err
}

// keepAnswer stores the answer on a run whose lock is held, still waiting, and says so in the thread.
func (r *Runner) keepAnswer(ctx context.Context, trail *Trail, actor, answererID, body, lockKey string, answer harness.QuestionAnswer) (*Trail, error) {
	ctx = context.WithoutCancel(ctx)
	err := errTurnGone
	if o := r.run(trail.ID); o != nil {
		err = o.keepAnswer(trail.Question.RequestID, answererID, answer)
	}
	if errors.Is(err, errTurnGone) {
		err = r.keepParkedAnswer(ctx, trail, answererID, answer)
	}
	if err != nil {
		return nil, err
	}
	if _, err := r.threads.PostMessage(ctx, trail.ConversationID, actor, body); err != nil {
		r.log.Warn("plays: answer kept but its message did not post", "trail", trail.ID, "error", err)
	}
	if err := r.threads.PostSystemMessage(ctx, trail.ConversationID, trail.StarterID, waitsForLock(lockKey)); err != nil {
		r.log.Warn("plays: say an answered run waits failed", "trail", trail.ID, "error", err)
	}
	r.recordFollowUps(ctx, trail, actor, answer)
	// What it waits for may have come free before the answer was stored.
	r.Kick()
	return r.trails.GetTrail(ctx, trail.ID)
}

// keepParkedAnswer is keepAnswer for a run whose turn closed under its question.
func (r *Runner) keepParkedAnswer(ctx context.Context, read *Trail, answererID string, answer harness.QuestionAnswer) error {
	release, err := r.resumes.acquire(ctx, read.ID)
	if err != nil {
		return err
	}
	defer release()
	trail, err := r.stillAsking(ctx, read)
	if err != nil {
		return err
	}
	return r.storeAnswer(ctx, trail, answererID, answer)
}

// takes is whether the answer is one to this question: by the id the page showed, or, from an app that sends none, by what
// it names and picked.
func (q *TrailQuestion) takes(requestID string, answer harness.QuestionAnswer) bool {
	if requestID != "" {
		return requestID == q.RequestID
	}
	return answer.Fits(&q.Question)
}

// stillAsking reads the run again under its lock, and fails when it no longer waits on the question it was read with, or
// has somebody's answer to it by now.
func (r *Runner) stillAsking(ctx context.Context, read *Trail) (*Trail, error) {
	trail, err := r.trails.GetTrail(ctx, read.ID)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", read.ID, err)
	}
	if trail.State != TrailWaiting || trail.Question == nil {
		return nil, errNotWaiting
	}
	if trail.LastError != "" {
		return nil, errBeingStopped
	}
	if trail.Question.RequestID != read.Question.RequestID {
		return nil, errAsksOther
	}
	if read.Question.Answer == nil && trail.Question.Answer != nil {
		return nil, errAnsweredAlready
	}
	return trail, nil
}

// claimAnswered is stillAsking for whoever sets the run going again: it returns the run claimed, as starting.
func (r *Runner) claimAnswered(ctx context.Context, read *Trail) (*Trail, error) {
	trail, err := r.stillAsking(ctx, read)
	if err != nil {
		return nil, err
	}
	claimed, err := r.trails.ClaimTrail(ctx, trail.ID, TrailWaiting, TrailStarting)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, errNotWaiting
	}
	trail.State = TrailStarting
	return trail, nil
}

// storeAnswer writes the kept answer, or leaves the trail as it was when it cannot.
func (r *Runner) storeAnswer(ctx context.Context, trail *Trail, answererID string, answer harness.QuestionAnswer) error {
	question := *trail.Question
	question.Answer, question.AnswererID, question.AnswerSent = &answer, answererID, false
	unanswered := trail.Question
	trail.Question = &question
	if err := r.trails.UpdateTrail(ctx, trail); err != nil {
		trail.Question = unanswered
		return fmt.Errorf("keep the answer of run %s: %w", trail.ID, err)
	}
	r.publishLive(ctx, trail)
	return nil
}

// keepAnswer stores the answer on the live turn's trail without handing it to the harness; errTurnGone when the turn no
// longer waits on the question.
func (o *trailObserver) keepAnswer(requestID, answererID string, answer harness.QuestionAnswer) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() || o.trail.State != TrailWaiting || o.trail.Question == nil || o.trail.Question.Answer != nil {
		return errTurnGone
	}
	if o.trail.Question.RequestID != requestID {
		return errAsksOther
	}
	return o.r.storeAnswer(o.ctx, o.trail, answererID, answer)
}

// waitsForLock is the thread's line for an answered run that waits for what it shares.
func waitsForLock(lockKey string) string {
	what := "the other run of its auto play is done"
	if parts := strings.SplitN(lockKey, ":", 3); len(parts) == 3 && parts[0] == "resource" {
		what = parts[2] + " is free"
	}
	if strings.HasPrefix(lockKey, "pull_request:") {
		what = "the other run on its pull request is done"
	}
	return "The run goes on with this answer once " + what + "."
}

// resumeAnswered lets the answered runs whose lock is free go on, ahead of the queued ones: they started first.
func (r *Runner) resumeAnswered(ctx context.Context, pass *queuePass) error {
	waiting, err := r.trails.ListAnsweredWaiting(ctx)
	if err != nil {
		return err
	}
	for _, trail := range waiting {
		free, held, _, err := r.trailLock(ctx, trail.ID)
		if err != nil {
			return err
		}
		if !held {
			r.goOn(ctx, pass, trail)
		}
		// Only what it shares is in the way by now, when its computer is back.
		if held && trail.Question.WaitsFor != "" && r.reachable(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), trail) == nil {
			r.noteBack(ctx, trail.ID)
		}
		free()
	}
	return nil
}

// goOn hands a kept answer to the run's turn, or to a fresh one, as Answer would have, once its computer can take it: at
// boot the queue starts before a runner is back.
func (r *Runner) goOn(ctx context.Context, pass *queuePass, trail *Trail) {
	ctx, cancel := context.WithTimeout(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), dispatchTimeout)
	defer cancel()
	answer := *trail.Question.Answer
	err := r.reachable(ctx, trail)
	var refusal *HarnessRefusal
	if errors.As(err, &refusal) {
		r.noteWait(ctx, pass, trail.ID, refusal)
	}
	if err == nil {
		err = r.sendKept(ctx, trail, answer)
	}
	if err != nil && !errors.Is(err, apperrs.ErrConflict) {
		r.log.Warn("plays: let an answered run go on failed, trying again", "trail", trail.ID, "error", err)
		pass.wakeAt(pass.now.Add(heldRetry))
	}
}

// sendKept sends the answer, unless the harness may have it already: then its turn is looked for first, by the id it
// went out under, and only one that never arrived goes out again.
func (r *Runner) sendKept(ctx context.Context, trail *Trail, answer harness.QuestionAnswer) error {
	if !trail.Question.AnswerSent || r.turnOpen(trail.ID) {
		_, err := r.goOnWith(ctx, trail, trail.Question.AnswererID, answer)
		return err
	}
	release, err := r.resumes.acquire(ctx, trail.ID)
	if err != nil {
		return err
	}
	defer release()
	if trail, err = r.claimAnswered(ctx, trail); err != nil {
		return err
	}
	question := *trail.Question
	question.WaitsFor, question.WaitsSince = "", nil
	trail.Question = &question
	r.followAgain(context.WithoutCancel(ctx), trail, r.targetTitleAs(ctx, trail))
	return nil
}

// turnOpen is whether a turn of the run is open here.
func (r *Runner) turnOpen(trailID string) bool {
	o := r.run(trailID)
	return o != nil && !o.done.Load()
}

// noteBack forgets the computer an answered run waited for.
func (r *Runner) noteBack(ctx context.Context, trailID string) {
	r.updateWait(ctx, trailID, func(q *TrailQuestion) bool {
		q.WaitsFor, q.WaitsSince = "", nil
		return true
	})
}

// updateWait changes what an answered run waits for, unless it goes on or is stopped meanwhile, and returns the run it saved,
// nil for none.
func (r *Runner) updateWait(ctx context.Context, trailID string, change func(q *TrailQuestion) bool) *Trail {
	release, err := r.resumes.acquire(ctx, trailID)
	if err != nil {
		return nil
	}
	defer release()
	trail, err := r.trails.GetTrail(ctx, trailID)
	if err != nil {
		r.log.Warn("plays: read an answered run that waits", "trail", trailID, "error", err)
		return nil
	}
	if trail.State != TrailWaiting || trail.Question == nil || trail.Question.Answer == nil {
		return nil
	}
	question := *trail.Question
	if !change(&question) {
		return nil
	}
	trail.Question = &question
	r.save(ctx, trail)
	return trail
}

// noteWait records and says, once, which computer the answered run waits for; one that has yet to reconnect after a boot
// is given its time first.
func (r *Runner) noteWait(ctx context.Context, pass *queuePass, trailID string, refusal *HarnessRefusal) {
	if pass.now.Sub(r.booted) < heldRetry {
		return
	}
	name, now := cmp.Or(refusal.Computer, "its computer"), r.now().UTC()
	says := "The run goes on with this answer once " + name + " can take it: " + refusal.Error()
	if refusal.Reason == RefusalUnpaired && refusal.Computer == "" {
		// The run is tied to that one, so the refusal's own advice, to add a computer, would not help it.
		name = "a computer that was removed"
		says = "The run can't go on with this answer: the computer it is on was removed from Nexul, or is no longer shared with whoever started the run. It can only be stopped."
	}
	trail := r.updateWait(ctx, trailID, func(q *TrailQuestion) bool {
		if q.WaitsFor == name {
			return false
		}
		q.WaitsFor, q.WaitsSince = name, &now
		return true
	})
	if trail == nil {
		return
	}
	r.note(ctx, trail, says)
	r.kickQuestions()
}

// reachable fails while the computer a fresh turn would go to can't take it; a turn still open needs no asking.
func (r *Runner) reachable(ctx context.Context, trail *Trail) error {
	to := trailTarget(trail)
	if to.HarnessProjectID == "" || r.turnOpen(trail.ID) {
		return nil
	}
	_, err := r.harness.ResolveRecordedTarget(ctx, trail.StarterID, trail.ProjectID, HarnessChoice{ComputerID: to.ComputerID,
		HarnessProjectID: to.HarnessProjectID, Worktree: to.Worktree, Provider: to.Provider, Model: to.Model, ModelOptions: to.ModelOptions,
		EveryTool: mayDoAll(trail.Toolset, trail.HeldTo, trail.MCPServerIDs)})
	return err
}

// keepsAnswer is whether an answered run's fresh turn ended without the agent ever having the answer: its computer went
// away, or Nexul restarted before the harness had it.
func (o *trailObserver) keepsAnswer(result harness.TurnResult) bool {
	_, answer := o.trail.promptID()
	return o.stopReason == "" && answer && o.trail.State == TrailStarting && (result.Unreached || o.reopened && result.SessionGone)
}

// waitAgain puts such a run back to waiting with its answer on it, for the queue to try again.
func (o *trailObserver) waitAgain(result harness.TurnResult) {
	if result.SessionGone {
		o.sent(false)
	}
	o.trail.State, o.trail.HarnessSessionID = TrailWaiting, o.priorThread
	// The turn never reached the harness, so it used nothing.
	o.trail.Turns = o.trail.Turns[:max(0, len(o.trail.Turns)-1)]
	o.r.save(o.ctx, o.trail)
	if result.SessionGone {
		o.r.Kick()
		return
	}
	time.AfterFunc(heldRetry, func() {
		defer logging.Recover(o.r.log, "play run kept answer")
		o.r.Kick()
	})
}

// sent notes whether the harness may have the run's answer by now; for a turn that carries none it changes nothing.
func (o *trailObserver) sent(maybe bool) {
	if _, answer := o.trail.promptID(); !answer {
		return
	}
	question := *o.trail.Question
	question.AnswerSent = maybe
	o.trail.Question = &question
}
