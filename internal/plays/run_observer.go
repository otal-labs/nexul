package plays

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

type trailObserver struct {
	r           *Runner
	trail       *Trail
	targetTitle string
	resumed     bool
	// reopened is a turn a restart cut off while it was opening, followed by the id it was sent under.
	reopened bool
	// priorThread is the thread a run's earlier turns were on when this one started, "" for its first.
	priorThread string
	ctx         context.Context // detached, so the terminal state is saved even after the turn is cancelled
	cancel      context.CancelCauseFunc

	mu    sync.Mutex
	timer *time.Timer
	// done is written under mu and read without it by whoever may not wait out a harness that hangs.
	done       atomic.Bool
	stopReason string
	// opened hears, once, whether a continued turn found its harness thread gone (true) or got going (false); nil otherwise.
	opened chan bool
	// before is a continued trail as it had ended, which a gone thread puts back.
	before *Trail
	// read holds the memories this turn already noted as read, so a step's later updates write nothing.
	read map[string]bool
	// lastSteer closes once the newest steer handed to the run is taken in or dropped, under mu.
	lastSteer <-chan struct{}
	// waitingSteers counts the steers handed to the run and not yet taken in or dropped, under mu.
	waitingSteers int
	// answered is set from an answer until the harness next shows life, while the shorter answer window runs, under mu.
	answered bool
	// asked holds the starter's approvals waiting while the run is going, which hold its window open, under mu.
	asked map[string]bool
}

// signalOpen tells a waiting Continue how the turn opened; only the first word counts.
func (o *trailObserver) signalOpen(gone bool) {
	if o.opened == nil {
		return
	}
	select {
	case o.opened <- gone:
	default:
	}
}

// OnOpening records the harness session before the prompt goes to it, so a restart in that moment finds the agent.
func (o *trailObserver) OnOpening(sessionID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	opened := sessionID != ""
	if !opened {
		sessionID = o.priorThread
	}
	o.trail.HarnessSessionID = sessionID
	o.sent(opened)
	o.r.save(o.ctx, o.trail)
}

// end finishes the run, except one the server's own shutdown cut: that shutdown closes the way to every computer first, so
// the agent works on, and the next boot follows the run from its trail as it stands. One stopped while it was opening
// keeps the thread its prompt went to, where the next boot finds the agent if this one is cut off looking for it.
func (o *trailObserver) end(result harness.TurnResult, replyMessageID, note string) {
	if o.r.shuttingDown() && result.State == harness.TurnError && !result.SessionGone {
		return
	}
	if o.keepsAnswer(result) {
		o.waitAgain(result)
		return
	}
	if o.trail.State == TrailStarting && result.SessionGone {
		o.trail.HarnessSessionID = o.priorThread
		reason := restartedUnstarted
		if o.resumed {
			reason = restartedUnsent
		}
		result, note = harness.TurnResult{State: harness.TurnInterrupted, LastError: reason}, reason+"."
	}
	o.r.finish(o.ctx, o.trail, o.targetTitle, result, replyMessageID, note)
}

// The ends of a run whose prompt had not reached the harness when Nexul restarted: its first, or a message or an answer.
const (
	restartedUnstarted = "Nexul restarted before the run started"
	restartedUnsent    = "Nexul restarted before the agent got the last message"
)

func (o *trailObserver) OnStarted(sessionID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.timer.Reset(o.r.silence)
	o.trail.State = TrailRunning
	o.trail.HarnessSessionID = sessionID
	defer o.signalOpen(false)
	if o.resumed {
		o.r.save(o.ctx, o.trail)
		return
	}
	o.r.save(o.ctx, o.trail, o.r.startedEvent(o.trail, o.targetTitle))
}

// ponytail: one trail write per activity step; batch them if a busy turn ever makes the writer visible.
func (o *trailObserver) OnActivity(a harness.Activity) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.resetSilence()
	o.trail.AppendActivity(ActivityEntry(a))
	o.recordMemoryRead(ActivityEntry(a))
	o.r.save(o.ctx, o.trail)
}

func (o *trailObserver) OnSnapshot() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.resetSilence()
}

// resetSilence restarts the silence window unless the run is waiting on the user, whose silence is not the harness's.
func (o *trailObserver) resetSilence() {
	if o.trail.State == TrailWaiting {
		return
	}
	o.answered = false
	if len(o.asked) > 0 {
		return
	}
	o.timer.Reset(o.r.silence)
}

// awaitLifeAfterAnswer starts the shorter window an answered run has to show life in.
func (o *trailObserver) awaitLifeAfterAnswer() {
	o.answered = true
	o.timer.Reset(o.window())
}

// window is the silence the run is allowed now: an approval's wait and the usual one after it while a call waits on
// the starter, the answer window right after an answer, else the usual one.
func (o *trailObserver) window() time.Duration {
	if len(o.asked) > 0 {
		return approvalWait + o.r.silence
	}
	if o.answered {
		return min(o.r.silence, AnswerSilenceTimeout)
	}
	return o.r.silence
}

// OnQuestion parks the run: the trail waits, the silence timer stops, and the starter is told the run needs them.
func (o *trailObserver) OnQuestion(q harness.Question) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.timer.Stop()
	o.trail.State = TrailWaiting
	if kept := o.trail.Question; kept != nil && kept.RequestID == q.RequestID && kept.Answer != nil {
		// The harness still asks what was answered, so the answer never got there: the queue sends it, and nobody is asked again.
		o.sent(false)
		o.r.save(o.ctx, o.trail)
		o.r.Kick()
		return
	}
	o.trail.Question = &TrailQuestion{Question: q, AskedAt: o.r.now().UTC()}
	o.r.save(o.ctx, o.trail, o.r.waitingEvent(o.trail, o.targetTitle))
	o.r.kickQuestions()
}

// OnAnswered takes the answer given in the harness's own app to the question the trail waits on, and sets the run going again.
func (o *trailObserver) OnAnswered(a harness.AnsweredQuestion) {
	o.mu.Lock()
	defer o.mu.Unlock()
	q := o.trail.Question
	// An answer kept for its turn has not reached the harness, so one given there is the first it hears.
	if o.done.Load() || q == nil || q.RequestID != a.RequestID || (q.Answer != nil && o.trail.State != TrailWaiting) {
		return
	}
	q.Answer = &a.Answer
	o.trail.State = TrailRunning
	o.awaitLifeAfterAnswer()
	o.r.save(o.ctx, o.trail)
	o.r.recordFollowUps(o.ctx, o.trail, o.trail.StarterID, a.Answer)
}

// answer hands the answer to the question requestID to the live turn and sets the run going again; errTurnGone when the turn
// is no longer here.
func (o *trailObserver) answer(ctx context.Context, requestID string, answer harness.QuestionAnswer) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() || o.trail.Question == nil {
		return errTurnGone
	}
	if o.stopReason != "" {
		return fmt.Errorf("%w: the run is being stopped", apperrs.ErrConflict)
	}
	if o.trail.Question.RequestID != requestID {
		return errAsksOther
	}
	err := o.r.turns.Answer(ctx, o.trail.ConversationID, o.trail.Question.RequestID, answer)
	if errors.Is(err, apperrs.ErrNotFound) {
		return errTurnGone
	}
	// Answered already, in the harness or by a racing submit: the turn has its answer, so the run carries on.
	if err != nil && !errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("answer harness question: %w", err)
	}
	o.trail.Question.Answer = &answer
	o.trail.State = TrailRunning
	o.awaitLifeAfterAnswer()
	o.r.save(o.ctx, o.trail)
	return nil
}

// handOver lets the run go on in a turn of its own once claim has it: what this turn still hears would be saved over the
// answer. Without the claim it hears on.
func (o *trailObserver) handOver(claim func() error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := claim(); err != nil {
		return err
	}
	o.done.Store(true)
	o.timer.Stop()
	return nil
}

func (o *trailObserver) OnFinished(result harness.TurnResult, replyMessageID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.done.Store(true)
	o.timer.Stop()
	if result.SessionGone && o.before != nil {
		o.putBack()
		return
	}
	defer o.signalOpen(false)
	if o.trail.State == TrailWaiting && o.stopReason == "" && result.State != harness.TurnInterrupted {
		// The harness closed the turn under an unanswered question; the trail keeps waiting and the answer resumes it.
		return
	}
	if o.stopReason != "" {
		// Stop was requested on this trail; a race with the harness's own terminal state never reads as done.
		result.State = harness.TurnInterrupted
		if result.LastError == "" {
			result.LastError = o.stopReason
		}
	}
	o.end(result, replyMessageID, "")
}

// The lines a continued trail ends on when its harness thread was deleted, once the play did or didn't start again (ADR 0128).
const (
	threadGoneNote             = "This run's thread is gone from T3 Code; the play started again in a new run."
	threadGoneNotStartedNote   = "This run's thread is gone from T3 Code, and the play didn't start again: pick where it runs."
	threadGoneNotStartedPrefix = "This run's thread is gone from T3 Code, and the play didn't start again: "
)

// putBack returns a continued trail to how it had ended and tells Continue to run again, which notes how that went.
func (o *trailObserver) putBack() {
	o.trail.State, o.trail.EndedAt, o.trail.LastError = o.before.State, o.before.EndedAt, o.before.LastError
	o.r.save(o.ctx, o.trail)
	o.signalOpen(true)
}

// onSilence fails the run when the window elapses with nothing from the harness and stops its turn there; done makes the pipeline's later terminal a no-op.
func (o *trailObserver) onSilence() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return
	}
	o.done.Store(true)
	reason := stalledError + formatDuration(o.window())
	if o.answered {
		reason += " after its question was answered"
	}
	if len(o.asked) > 0 {
		reason += " while a call waited for its starter's approval"
	}
	o.end(harness.TurnResult{State: harness.TurnError, LastError: reason}, "", "Run failed: "+reason)
	ctx, cancel := context.WithTimeout(o.ctx, silenceInterruptTimeout)
	defer cancel()
	if err := o.r.turns.Interrupt(ctx, o.trail.ConversationID); err != nil {
		o.r.log.Warn("plays: harness interrupt after silence failed", "trail", o.trail.ID, "error", err)
	}
	o.cancel(errors.New(reason))
}

// stop asks the harness to interrupt; when it cannot, the run is closed here and the turn's context cancelled.
func (o *trailObserver) stop(ctx context.Context, reason string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() {
		return fmt.Errorf("%w: the run has already ended", apperrs.ErrConflict)
	}
	o.stopReason = reason
	o.r.note(ctx, o.trail, "Run "+reason+".")
	if err := o.r.turns.Interrupt(ctx, o.trail.ConversationID); err != nil {
		o.r.log.Warn("plays: harness interrupt failed, closing the trail", "trail", o.trail.ID, "error", err)
		o.done.Store(true)
		o.timer.Stop()
		o.end(harness.TurnResult{State: harness.TurnInterrupted, LastError: reason}, "", "")
		o.cancel(errors.New(reason))
	}
	return nil
}

// Stop interrupts an active run; the starter or a plays:write holder may, and the trail keeps its record.
func (r *Runner) Stop(ctx context.Context, trailID string) (*Trail, error) {
	trailID = strings.TrimSpace(trailID)
	if trailID == "" {
		return nil, fmt.Errorf("%w: trail id is required", apperrs.ErrInvalid)
	}
	trail, err := r.trails.GetTrail(ctx, trailID)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", trailID, err)
	}
	actor := actorID(ctx)
	if err := r.requireSteer(ctx, trail, "stop a run"); err != nil {
		return nil, err
	}
	if !trail.State.Active() {
		return nil, fmt.Errorf("%w: the run has already ended", apperrs.ErrConflict)
	}
	return r.stopRun(ctx, trail, "stopped by "+r.login(ctx, actor))
}

// stopRun interrupts trail's live turn, or closes the record when no turn is live here, ending it interrupted for reason.
func (r *Runner) stopRun(ctx context.Context, trail *Trail, reason string) (*Trail, error) {
	o := r.run(trail.ID)
	if o != nil {
		err := o.stop(ctx, reason)
		if err == nil {
			return r.trails.GetTrail(ctx, trail.ID)
		}
		// A turn that closed under its question is parked, not live, so its record is closed below.
		if !errors.Is(err, apperrs.ErrConflict) || trail.State != TrailWaiting {
			return nil, err
		}
	}
	// No live turn on this server (a restart mid-run, or a turn closed under its question): closing the record frees the target again.
	tgt, err := r.readTarget(ctx, trail.TargetType, trail.TargetID)
	if err != nil {
		r.log.Warn("plays: stop could not read the target", "trail", trail.ID, "error", err)
	}
	release, err := r.resumes.acquire(ctx, trail.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	// The run may have been between its row and its turn; that turn is the one to stop now.
	if now := r.run(trail.ID); now != nil && now != o {
		release()
		return r.stopRun(ctx, trail, reason)
	}
	claimed, err := r.trails.ClaimTrail(ctx, trail.ID, trail.State, TrailInterrupted)
	if err != nil {
		return nil, err
	}
	if !claimed {
		// An answer resumed it, or its turn ended, since it was read: stop it as it is now.
		fresh, err := r.trails.GetTrail(ctx, trail.ID)
		if err != nil {
			return nil, fmt.Errorf("get trail %s: %w", trail.ID, err)
		}
		if !fresh.State.Active() {
			return nil, fmt.Errorf("%w: the run has already ended", apperrs.ErrConflict)
		}
		release()
		return r.stopRun(ctx, fresh, reason)
	}
	r.finish(context.WithoutCancel(ctx), trail, tgt.title, harness.TurnResult{State: harness.TurnInterrupted, LastError: reason}, "", "Run "+reason+".")
	return trail, nil
}

// ResumeRunsAfterRestart follows again the runs whose turns only the previous process watched, and ends the Clarify rounds
// of runs that ended without ending theirs; call it at boot, before any run starts.
func (r *Runner) ResumeRunsAfterRestart(ctx context.Context) error {
	trails, err := r.trails.ListRunningTrails(ctx)
	if err != nil {
		return fmt.Errorf("list running trails: %w", err)
	}
	for _, trail := range trails {
		// Boot has no signed-in actor and the target reads check permissions, so read as the run's starter.
		tgt, err := r.readTarget(identity.WithActor(ctx, identity.Actor{ID: trail.StarterID}), trail.TargetType, trail.TargetID)
		if err != nil {
			r.log.Warn("plays: restart could not read the run's target", "trail", trail.ID, "error", err)
		}
		// A run the harness never accepted has no thread to follow.
		if trail.HarnessSessionID == "" || trail.ConversationID == "" {
			r.finish(ctx, trail, tgt.title, harness.TurnResult{State: harness.TurnInterrupted, LastError: restartedUnstarted}, "", restartedUnstarted+".")
			continue
		}
		r.note(ctx, trail, "Nexul restarted; following the run in T3 Code again.")
		r.save(ctx, trail)
		r.followAgain(ctx, trail, tgt.title)
	}
	return errors.Join(r.endLeftoverRounds(ctx), r.finishStops(ctx))
}

// followAgain follows a run whose turn nobody here watches: a starting one by the id its latest prompt went out under.
func (r *Runner) followAgain(ctx context.Context, trail *Trail, title string) {
	req := agent.TurnRequest{ConversationID: trail.ConversationID, ViaUserID: trail.StarterID, Watch: true, Target: trailTarget(trail)}
	// Its prompt was on the way: the turn is found by its own id, and a first turn announces the start nobody has heard of.
	o := &trailObserver{trail: trail, targetTitle: title, resumed: true}
	if trail.State == TrailStarting {
		id, answer := trail.promptID()
		req.TurnID, req.OnlyTurn = id, !answer
		o.reopened, o.resumed, o.priorThread = true, id != trail.ID, trail.HarnessSessionID
		o.sent(true)
	}
	if !o.resumed {
		o.priorThread = ""
	}
	r.start(ctx, o, req)
}

// endLeftoverRounds frees the docs a crash between saving a run's end and ending its round left locked.
func (r *Runner) endLeftoverRounds(ctx context.Context) error {
	ended, err := r.trails.ListEndedTrailsWithRunningRound(ctx)
	if err != nil {
		return fmt.Errorf("list ended runs with a running round: %w", err)
	}
	for _, trail := range ended {
		r.endRound(ctx, trail)
	}
	return nil
}

// stopsWithin is how far back boot looks for runs whose Stop the last shutdown may have cut short: longer than the look for
// a stopped run's agent and a restart take together.
const stopsWithin = time.Hour

// finishStops takes up the Stops the last shutdown cut while they looked for an agent still starting; a run that is over
// is left alone. Stop interrupts an answered question's turn as a running one, so there is nothing to look for there.
func (r *Runner) finishStops(ctx context.Context) error {
	trails, err := r.trails.ListStoppedTrails(ctx, r.now().Add(-stopsWithin))
	if err != nil {
		return fmt.Errorf("list stopped trails: %w", err)
	}
	for _, trail := range trails {
		id, answer := trail.promptID()
		if answer || trail.ConversationID == "" {
			continue
		}
		target := trailTarget(trail)
		// Only a first turn makes a worktree, which is what the longer wait is for.
		target.Worktree = target.Worktree && id == trail.ID
		r.turns.TakeBack(ctx, agent.TurnRequest{ConversationID: trail.ConversationID, ViaUserID: trail.StarterID, TurnID: id, Target: target})
	}
	return nil
}

// finish is the run's terminal step; note is the runner's own reason for the thread, empty when the pipeline already posted one.
