package plays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// heldRetry is when an item none of its person's computers could take is tried again.
	heldRetry = time.Minute
	// dispatchTimeout bounds one start, so a hung tunnel cannot stall everyone's queue.
	dispatchTimeout = 30 * time.Second
	// queueRetry is how soon a failed pass is tried again.
	queueRetry = 5 * time.Second
)

// Kick wakes the dispatcher for another pass; it never blocks, and kicks during a pass fold into one more pass.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// HandleSlotsFreed is registered on play.run_finished, where a run ending frees its computer's room and its target.
func (r *Runner) HandleSlotsFreed(context.Context, eventbus.Event) error {
	r.Kick()
	return nil
}

// ComputerTopics are the pairing changes that may let one of a person's computers take a waiting run;
// HandleComputerChanged is subscribed to each.
var ComputerTopics = []string{"computer.paired", "computer.setup_confirmed", "computer.facts_changed", "computer.placement_changed"}

// HandleComputerChanged makes the person's queued runs due now and wakes the dispatcher, so a fixed gap need not wait
// out the minute.
func (r *Runner) HandleComputerChanged(ctx context.Context, ev eventbus.Event) error {
	if r.queue == nil {
		return nil
	}
	var p struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if p.UserID == "" {
		return nil
	}
	if err := r.queue.WakePerson(ctx, p.UserID, r.now().UTC()); err != nil {
		return apperrs.Retryable(fmt.Errorf("wake the queue of %s: %w", p.UserID, err))
	}
	r.Kick()
	return nil
}

// HandlePlayUpdated makes a saved play's queued runs due now, since its needs may now match another computer.
func (r *Runner) HandlePlayUpdated(ctx context.Context, ev eventbus.Event) error {
	if r.queue == nil {
		return nil
	}
	var p UpdatedEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if err := r.queue.WakePlay(ctx, p.Play.ID, r.now().UTC()); err != nil {
		return apperrs.Retryable(fmt.Errorf("wake the queued runs of play %s: %w", p.Play.ID, err))
	}
	r.Kick()
	return nil
}

// AutoPlayOffTopics are the changes that can end an auto play's say over its queued runs; HandleAutoPlayOff is subscribed to each.
var AutoPlayOffTopics = []string{TopicAutoPlayUpdated, TopicAutoPlayDeleted}

// HandleAutoPlayOff skips the queued runs of an auto play that was switched off or deleted, so a run held behind a
// busy ticket or an offline computer does not keep retrying for a rule that is gone. A run already dispatching goes on.
func (r *Runner) HandleAutoPlayOff(ctx context.Context, ev eventbus.Event) error {
	if r.queue == nil {
		return nil
	}
	var p struct {
		ID       string   `json:"id"`
		PlayID   string   `json:"play_id"`
		AutoPlay AutoPlay `json:"auto_play"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	id, playID, reason := p.ID, p.PlayID, "its auto play was removed"
	if ev.Topic == TopicAutoPlayUpdated {
		if p.AutoPlay.Enabled {
			return nil
		}
		id, playID, reason = p.AutoPlay.ID, p.AutoPlay.PlayID, "its auto play was switched off"
	}
	items, err := r.queue.ListQueuedByPlay(ctx, playID, ProjectScope{All: true})
	if err != nil {
		return apperrs.Retryable(fmt.Errorf("list the queued runs of play %s: %w", playID, err))
	}
	for _, it := range items {
		if it.AutoPlayID == id {
			r.logDecide(ctx, it, QueueQueued, QueueSkipped, reason)
		}
	}
	r.Kick()
	return nil
}

// HandleAutoPlayPersonChanged moves the queued runs of a run-as-person auto play onto the person now picked on it, so
// they wait on that person's order; dispatch checks the person as it does for any run.
func (r *Runner) HandleAutoPlayPersonChanged(ctx context.Context, ev eventbus.Event) error {
	if r.queue == nil {
		return nil
	}
	var p AutoPlayEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	a := p.AutoPlay
	if !a.Enabled || a.RunOn != RunOnPerson {
		return nil
	}
	items, err := r.queue.ListQueuedByPlay(ctx, a.PlayID, ProjectScope{All: true})
	if err != nil {
		return apperrs.Retryable(fmt.Errorf("list the queued runs of play %s: %w", a.PlayID, err))
	}
	moved := false
	for _, it := range items {
		if it.AutoPlayID != a.ID || it.PersonID == a.RunAs {
			continue
		}
		err := r.repoint(ctx, it, a.RunAs)
		if errors.Is(err, apperrs.ErrConflict) {
			continue
		}
		if err != nil {
			return apperrs.Retryable(fmt.Errorf("move queue item %s onto the new person: %w", it.ID, err))
		}
		moved = true
	}
	if moved {
		r.Kick()
	}
	return nil
}

// repoint moves a queued run onto personID, due now; ErrConflict once it is no longer queued.
func (r *Runner) repoint(ctx context.Context, it *QueueItem, personID string) error {
	it.PersonID = personID
	it.Reason, it.WaitingOn, it.NotBefore = "", nil, r.now().UTC()
	return r.queue.RepointQueueItem(ctx, it, r.queueEvent(TopicQueueUpdated, it))
}

// RunQueue starts queued auto runs until ctx ends. It passes once at boot, then on every kick, and on a timer to the
// next held item (a held computer's retry); it never polls.
func (r *Runner) RunQueue(ctx context.Context) {
	if r.queue == nil || r.facts == nil {
		return
	}
	if err := r.queue.RecoverDispatching(ctx); err != nil {
		r.log.Error("plays: recover the run queue", "error", err)
	}
	for {
		wait, err := r.dispatch(r.perPass(ctx))
		if err != nil {
			r.log.Error("plays: dispatch the run queue", "error", err)
			wait = queueRetry
		}
		if !wake.Sleep(ctx, wait, r.kick) {
			return
		}
	}
}

// queuePass is one pass's clock and the earliest time an item it held back may go.
type queuePass struct {
	now  time.Time
	next time.Time
	// pipelineEnded is whether the pass ended a pipeline's run without starting it.
	pipelineEnded bool
}

func (p *queuePass) wakeAt(t time.Time) {
	if t.After(p.now) && (p.next.IsZero() || t.Before(p.next)) {
		p.next = t
	}
}

// dispatch makes one pass over every person with a due item and returns how long to sleep, -1 for until kicked.
func (r *Runner) dispatch(ctx context.Context) (time.Duration, error) {
	pass := &queuePass{now: r.now().UTC()}
	if err := r.settleUndone(ctx); err != nil {
		return 0, err
	}
	if err := r.resumeAnswered(ctx, pass); err != nil {
		return 0, err
	}
	if err := r.advancePipelines(ctx, pass); err != nil {
		return 0, err
	}
	if err := errors.Join(r.queueGoalPieces(ctx, pass), r.queueAttempts(ctx, pass)); err != nil {
		return 0, err
	}
	people, err := r.queue.QueuedPeople(ctx, pass.now)
	if err != nil {
		return 0, fmt.Errorf("list people with queued runs: %w", err)
	}
	for _, person := range people {
		if err := r.dispatchPerson(ctx, pass, person); err != nil {
			return 0, err
		}
	}
	if pass.pipelineEnded {
		if err := r.advancePipelines(ctx, pass); err != nil {
			return 0, err
		}
	}
	if err := r.finishSweeps(ctx); err != nil {
		return 0, err
	}
	return r.untilNext(ctx, pass)
}

// untilNext is how long until something waiting may go after pass, -1 for until kicked.
func (r *Runner) untilNext(ctx context.Context, pass *queuePass) (time.Duration, error) {
	if r.undone.Load() {
		pass.wakeAt(pass.now.Add(queueRetry))
	}
	next, ok, err := r.queue.NextNotBefore(ctx, pass.now)
	if err != nil {
		return 0, fmt.Errorf("read the next held run: %w", err)
	}
	if ok {
		pass.wakeAt(next)
	}
	closes, ok, err := r.queue.NextStartBy(ctx, pass.now)
	if err != nil {
		return 0, fmt.Errorf("read the next sweep window to close: %w", err)
	}
	if ok {
		pass.wakeAt(closes)
	}
	if pass.next.IsZero() {
		return -1, nil
	}
	return max(pass.next.Sub(r.now().UTC()), 0), nil
}

// stepFailed logs a queued run's failed read or write and has the queue pass again soon: nothing else may ever wake it, and
// a run left dispatching holds its lock.
func (r *Runner) stepFailed(msg string, args ...any) {
	r.log.Error(msg, args...)
	r.undone.Store(true)
}

// settleUndone settles the runs an earlier pass left dispatching when a write of its failed. Only the dispatcher starts
// queued runs, one after the other, so between passes none is truly dispatching.
func (r *Runner) settleUndone(ctx context.Context) error {
	if !r.undone.Swap(false) {
		return nil
	}
	if err := r.queue.RecoverDispatching(ctx); err != nil {
		r.undone.Store(true)
		return fmt.Errorf("settle the runs left dispatching: %w", err)
	}
	return nil
}

// dispatchPerson starts a person's due items, highest priority then oldest first, each on the first of their computers
// that can take it (ADR 0165); a started run takes its computer's room, which the next item's count sees.
func (r *Runner) dispatchPerson(ctx context.Context, pass *queuePass, person string) error {
	items, err := r.queue.ListDue(ctx, person, pass.now)
	if err != nil {
		return fmt.Errorf("list the queue of %s: %w", person, err)
	}
	for _, it := range items {
		r.dispatchItem(ctx, pass, it)
		if it.PipelineRunID != "" && it.Status != QueueQueued && it.Status != QueueDispatching && it.Status != QueueStarted {
			pass.pipelineEnded = true
		}
	}
	return nil
}

// dispatchItem starts it, holds it, or decides it.
func (r *Runner) dispatchItem(ctx context.Context, pass *queuePass, it *QueueItem) {
	if it.StartBy != nil && !pass.now.Before(*it.StartBy) {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, "its sweep's window closed before it could start")
		return
	}
	trails, err := r.trails.ListTrailsByTarget(ctx, it.TargetType, it.TargetID)
	if err != nil {
		r.stepFailed("plays: read the trails of a queued run's target", "item", it.ID, "error", err)
		return
	}
	if slices.ContainsFunc(trails, func(t *Trail) bool { return t.State.Active() }) {
		r.hold(ctx, it, ReasonTicketBusy)
		return
	}
	if r.pipelineHeld(ctx, it) {
		return
	}
	standing, stop := r.goalHeld(ctx, it)
	if stop {
		return
	}
	free, held, err := r.lockHeld(ctx, it)
	if err != nil || held {
		return
	}
	defer free()
	play, tgt, v, err := r.recheck(ctx, it, trails)
	if err != nil {
		r.stepFailed("plays: check a queued run again", "item", it.ID, "error", err)
		return
	}
	if v.moveTo != "" {
		r.moveTo(ctx, it, v.moveTo)
		return
	}
	if v.status == QueueDidntRun {
		r.failedTrail(ctx, it, v.reason)
	}
	if v.status != QueueQueued {
		r.logDecide(ctx, it, QueueQueued, v.status, v.reason)
		return
	}
	caps, err := r.checkCaps(ctx, it, pass.now)
	if err != nil {
		r.stepFailed("plays: check a queued run against the caps", "item", it.ID, "error", err)
		return
	}
	if caps.refused != "" {
		r.noticeCap(ctx, it.WorkspaceID, caps.caps, caps.used, pass.now)
		r.failedTrail(ctx, it, caps.refused)
		r.logDecide(ctx, it, QueueQueued, QueueDidntRun, caps.refused)
		return
	}
	r.startQueued(ctx, it, play, tgt, pass.now, caps, standing, free)
}

// moveTo puts it on its auto play's new person, as HandleAutoPlayPersonChanged would, and passes again for them.
func (r *Runner) moveTo(ctx context.Context, it *QueueItem, personID string) {
	if err := r.repoint(ctx, it, personID); err != nil && !errors.Is(err, apperrs.ErrConflict) {
		r.stepFailed("plays: move a queued run onto its new person", "item", it.ID, "error", err)
		return
	}
	r.Kick()
}

// hold keeps it queued with reason, writing only when the reason changed so a pass over a busy ticket costs no write.
func (r *Runner) hold(ctx context.Context, it *QueueItem, reason string) {
	if it.Reason == reason {
		return
	}
	r.logDecide(ctx, it, QueueQueued, QueueQueued, reason)
}

func (r *Runner) logDecide(ctx context.Context, it *QueueItem, from, to QueueStatus, reason string) {
	if err := r.decide(ctx, it, from, to, reason); err != nil && !errors.Is(err, apperrs.ErrConflict) {
		r.stepFailed("plays: move a queued run", "item", it.ID, "to", to, "error", err)
	}
}

// startQueued launches it on its person's first ready computer under a trail id written onto the row first, so a crash
// mid-start leaves no second run behind. marked is called once the row says the run is starting.
func (r *Runner) startQueued(ctx context.Context, it *QueueItem, play *Play, tgt target, now time.Time, caps capCheck, standing bool, marked func()) {
	held := *it
	it.TrailID = ids.New()
	if err := r.move(ctx, it, QueueQueued, QueueDispatching, "", false); err != nil {
		it.TrailID = ""
		if !errors.Is(err, apperrs.ErrConflict) {
			r.stepFailed("plays: mark a queued run dispatching", "item", it.ID, "error", err)
		}
		return
	}
	marked()
	// A run its event's call queued under ask-first tools is held to them, whoever's computer takes it (ADR 0236).
	runCtx, cancel := context.WithTimeout(eventbus.WithHeldTo(identity.WithActor(ctx, identity.Actor{ID: it.PersonID}), it.HeldTo), dispatchTimeout)
	defer cancel()
	trail := &Trail{
		ID: it.TrailID, WorkspaceID: it.WorkspaceID, PlayID: play.ID, PlayLabel: play.Label, TargetType: it.TargetType,
		TargetID: it.TargetID, ProjectID: it.ProjectID, StarterID: it.PersonID, Via: it.Via, SelectedMemoryIDs: normalizeIDs(tgt.memoryIDs),
		State: TrailStarting, StartedAt: now,
		// The front of the queue asked already; a merge while the start picks a computer must still not start it.
		RefuseStranger: it.TargetType == TargetTicket && !it.OwnDevice,
	}
	// A goal piece or a pipeline's play runs on the computers of the person who agreed, never one shared with them; a standing yes is no press,
	// so a computer that takes no auto plays does not take it.
	pick := HarnessChoice{Repository: it.Repository, Auto: it.AutoPlayID != "" || standing, Assigned: it.Moment == MomentTicketAssigned, OwnOnly: it.GoalID != "" || it.PipelineRunID != ""}
	err := r.asAttempt(ctx, it, trail, &tgt, &pick)
	if err == nil {
		_, err = r.launch(runCtx, play, trail, tgt, pick, launchQueued)
	}
	if err == nil {
		r.logDecide(ctx, it, QueueDispatching, QueueStarted, "")
		r.noticeCap(ctx, it.WorkspaceID, caps.caps, caps.used+1, now)
		return
	}
	var refusal *HarnessRefusal
	if errors.As(err, &refusal) && onlyFull(refusal.PassedOver) {
		it.WaitingOn = refusal.PassedOver
		r.requeue(ctx, it, refusal.Reason, held, now)
		return
	}
	if refusal != nil {
		it.WaitingOn = refusal.PassedOver
		r.requeue(ctx, it, refusal.Reason, held, now.Add(heldRetry))
		return
	}
	if skip := startSkip(err); skip != "" {
		it.TrailID = ""
		r.logDecide(ctx, it, QueueDispatching, QueueSkipped, skip)
		return
	}
	if errors.Is(err, apperrs.ErrConflict) {
		r.requeue(ctx, it, ReasonTicketBusy, held, now)
		return
	}
	if _, gerr := r.trails.GetTrail(ctx, it.TrailID); gerr != nil {
		it.TrailID = ""
	}
	r.logDecide(ctx, it, QueueDispatching, QueueDidntRun, r.whyNot(ctx, it.PersonID, it.PlayLabel, it.TargetType, err))
}

// startSkip is why a start that failed with err is skipped for good, "" for any other failure.
func startSkip(err error) string {
	for skipped, why := range map[error]string{ErrAttemptKept: attemptKeptSkip, ErrAttemptDone: attemptDoneSkip, ErrStrangerTicket: strangerSkip} {
		if errors.Is(err, skipped) {
			return why
		}
	}
	return ""
}

// onlyFull is whether every computer that could not take a run was only full, or left out by the auto play's rule, with one full: a run ending frees one and kicks the
// queue, so the run waits for that rather than a retry.
func onlyFull(passed []PassedOver) bool {
	return slices.ContainsFunc(passed, func(p PassedOver) bool { return p.Why == "full" }) &&
		!slices.ContainsFunc(passed, func(p PassedOver) bool { return p.Why != "full" && p.Why != "rule_out" && p.Why != "no_auto_plays" })
}

// requeue puts a dispatching item back in its queue without the trail it never got, announcing it only when it waits
// for a new reason or on different computers, so a held run's retry every minute stays quiet.
func (r *Runner) requeue(ctx context.Context, it *QueueItem, reason string, held QueueItem, notBefore time.Time) {
	it.TrailID, it.NotBefore = "", notBefore
	changed := reason != held.Reason || !slices.Equal(it.WaitingOn, held.WaitingOn)
	if err := r.move(ctx, it, QueueDispatching, QueueQueued, reason, changed); err != nil {
		r.stepFailed("plays: put a queued run back", "item", it.ID, "error", err)
	}
}

// verdict is what the check at the front of the queue decided: queued to go ahead, else skipped or didn't run, and why;
// moveTo names the person a run-as-person auto play now runs as, whose order the run moves to before it goes.
type verdict struct {
	status QueueStatus
	reason string
	moveTo string
}

var goAhead = verdict{status: QueueQueued}

func skip(reason string) verdict { return verdict{status: QueueSkipped, reason: reason} }

// recheck checks a run again at the front of its queue against current data. An auto run skips the play's show-when
// stage, which only places its button; a stage limit is a "Stage is" condition.
func (r *Runner) recheck(ctx context.Context, it *QueueItem, trails []*Trail) (*Play, target, verdict, error) {
	a, play, v, err := r.recheckRecords(ctx, it)
	if err != nil || v != goAhead {
		return nil, target{}, v, err
	}
	f, v, err := r.recheckFacts(ctx, it)
	if err != nil || v != goAhead {
		return nil, target{}, v, err
	}
	if err := r.checkPlay(ctx, it.PersonID, play, f.ProjectID); err != nil {
		if permissions.Unread(err) {
			return nil, target{}, goAhead, fmt.Errorf("check play %s: %w", play.ID, err)
		}
		why := r.whyNot(ctx, it.PersonID, it.PlayLabel, it.TargetType, err)
		if errors.Is(err, apperrs.ErrInvalid) {
			return nil, target{}, skip(why), nil
		}
		return nil, target{}, verdict{status: QueueDidntRun, reason: why}, nil
	}
	if v := stillMatches(a, it, f); v != goAhead {
		return nil, target{}, v, nil
	}
	if ran := ranSince(it, trails); ran != nil {
		return nil, target{}, skip(fmt.Sprintf("already ran: %s started %s here while this run waited", r.login(ctx, ran.StarterID), it.PlayLabel)), nil
	}
	gone, err := r.pullRequestGone(ctx, it)
	if err != nil {
		return nil, target{}, goAhead, err
	}
	if gone != "" {
		return nil, target{}, skip(gone), nil
	}
	tgt, v, err := r.queuedTarget(ctx, it)
	if err != nil || v != goAhead {
		return nil, target{}, v, err
	}
	if a != nil {
		tgt.memoryIDs, tgt.computerRule = a.MemoryIDs, a.ComputerRule
	}
	return play, tgt, goAhead, nil
}

// ranSince is the run of it's play that started on its target after it was queued, nil for none; an attempt is queued
// because one did.
func ranSince(it *QueueItem, trails []*Trail) *Trail {
	i := slices.IndexFunc(trails, func(t *Trail) bool { return t.PlayID == it.PlayID && !t.StartedAt.Before(it.QueuedAt) })
	if i < 0 || it.AttemptsID != "" {
		return nil
	}
	return trails[i]
}

// recheckFacts reads the run's target again: one deleted, or in a project the run is not held to, skips it.
func (r *Runner) recheckFacts(ctx context.Context, it *QueueItem) (Facts, verdict, error) {
	f, err := r.facts.Facts(ctx, it.TargetType, it.TargetID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return Facts{}, skip(fmt.Sprintf("the %s was deleted", it.TargetType)), nil
	}
	if err != nil {
		return Facts{}, goAhead, fmt.Errorf("read %s %s: %w", it.TargetType, it.TargetID, err)
	}
	f.Service = it.Service
	if outsideHeld(it.HeldTo, f.ProjectID) {
		return Facts{}, skip(outsideHeldSkip), nil
	}
	return f, goAhead, nil
}

// queuedTarget reads a queued run's target as its person, with what its moment carried. A stack run handed nothing of
// its stack has nothing to diagnose, so a read its person is refused, or a deploy gone, is didn't run; a store error is
// tried again.
func (r *Runner) queuedTarget(ctx context.Context, it *QueueItem) (target, verdict, error) {
	tgt, err := r.readTarget(identity.WithActor(ctx, identity.Actor{ID: it.PersonID}), it.TargetType, it.TargetID)
	if permissions.Unread(err) {
		return target{}, goAhead, err
	}
	if err != nil {
		return target{}, verdict{status: QueueDidntRun, reason: r.whyNot(ctx, it.PersonID, it.PlayLabel, it.TargetType, err)}, nil
	}
	tgt.service, tgt.outageID, tgt.wake, tgt.deployID = it.Service, it.OutageID, it.Wake, it.DeployID
	if it.TargetType != TargetStack {
		return tgt, goAhead, nil
	}
	err = r.readStack(ctx, it.PersonID, it.TargetID, &tgt)
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrInvalid) {
		return target{}, verdict{status: QueueDidntRun, reason: "could not read the stack: " + httpx.Message(err)}, nil
	}
	return tgt, goAhead, err
}

// recheckRecords reads the item's auto play and play again: removed, switched off, or waiting for another moment skips
// it. A run an automation queued has no auto play, so only its play is read.
func (r *Runner) recheckRecords(ctx context.Context, it *QueueItem) (*AutoPlay, *Play, verdict, error) {
	if it.AutoPlayID == "" {
		play, v, err := r.recheckPlay(ctx, it)
		return nil, play, v, err
	}
	a, err := r.plays.GetAutoPlay(ctx, it.AutoPlayID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, skip("its auto play was removed"), nil
	}
	if err != nil {
		return nil, nil, goAhead, fmt.Errorf("get auto play %s: %w", it.AutoPlayID, err)
	}
	if !a.Enabled {
		return nil, nil, skip("its auto play was switched off"), nil
	}
	if a.Moment != it.Moment {
		return nil, nil, skip("its auto play now waits for another moment"), nil
	}
	if a.RunOn == RunOnPerson && a.RunAs != it.PersonID {
		return nil, nil, verdict{status: QueueQueued, moveTo: a.RunAs}, nil
	}
	play, v, err := r.recheckPlay(ctx, it)
	return a, play, v, err
}

func (r *Runner) recheckPlay(ctx context.Context, it *QueueItem) (*Play, verdict, error) {
	play, err := r.plays.Get(ctx, it.PlayID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, skip("the play was removed"), nil
	}
	if err != nil {
		return nil, goAhead, fmt.Errorf("get play %s: %w", it.PlayID, err)
	}
	return play, goAhead, nil
}

// stillMatches checks the moment, the conditions, and the person against the target as it stands now; a run an
// automation queued has no moment or conditions, only its person.
func stillMatches(a *AutoPlay, it *QueueItem, f Facts) verdict {
	if f.Merged {
		return skip("the ticket was merged into another")
	}
	// The gate asked this when the run was queued; a stranger's ticket merged in since must not start it unattended.
	if f.Stranger && !it.OwnDevice {
		return skip(strangerSkip)
	}
	if a == nil {
		return samePerson(it.RunOn, it.PersonID, f)
	}
	if f.Archived {
		return skip("the doc was archived")
	}
	if reason := momentGone(a, f); reason != "" {
		return skip(reason)
	}
	if !a.Conditions.holds(f) {
		return skip("its conditions no longer hold")
	}
	return samePerson(a.RunOn, it.PersonID, f)
}

func samePerson(runOn RunOn, personID string, f Facts) verdict {
	if runOn == RunOnDeveloper && f.Developer != personID {
		return skip("the developer changed")
	}
	if runOn == RunOnTester && f.Tester != personID {
		return skip("the tester changed")
	}
	return goAhead
}

// momentGone says why a's moment no longer holds on the target, "" while it does.
func momentGone(a *AutoPlay, f Facts) string {
	switch a.Moment {
	case MomentTicketUnblocked:
		if f.Blocked {
			return "no longer unblocked"
		}
	case MomentTicketEnteredStage:
		if a.MomentStage != nil && f.Stage != *a.MomentStage {
			return "no longer in " + string(*a.MomentStage)
		}
		return alreadyClaimed(a, f)
	case MomentTicketDeveloperSet:
		if f.Developer == "" {
			return "no longer has a developer"
		}
	case MomentTicketTesterSet:
		if f.Tester == "" {
			return "no longer has a tester"
		}
	}
	return ""
}

// lockHeld holds it while another run holding its lock goes; held when it waits, and an error only after logging it. Until
// free is called no answered run takes the lock.
func (r *Runner) lockHeld(ctx context.Context, it *QueueItem) (free func(), held bool, err error) {
	free, held, err = r.checkLock(ctx, it.ID, it.LockKey)
	if err != nil {
		r.stepFailed("plays: check a queued run's lock", "item", it.ID, "error", err)
		return nil, true, err
	}
	if held {
		free()
		r.hold(ctx, it, ReasonOneAtATime)
	}
	return free, held, nil
}

// checkLock says whether a run other than itemID's holds lockKey. Until free is called nobody else's check of it passes,
// so the caller marks its run as going first.
func (r *Runner) checkLock(ctx context.Context, itemID, lockKey string) (free func(), held bool, err error) {
	if lockKey == "" {
		return func() {}, false, nil
	}
	free, err = r.lockStarts.acquire(ctx, lockKey)
	if err != nil {
		return nil, false, err
	}
	held, err = r.queue.LockHeld(ctx, lockKey, itemID)
	if err != nil {
		free()
		return nil, false, err
	}
	return free, held, nil
}
