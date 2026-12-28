package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// jobIdle is how long the loop sleeps with no job switched on, and how often it drops runs past JobRunRetention.
	jobIdle = time.Hour
	// jobRetry is how long the loop waits after a pass failed to read or write.
	jobRetry = 30 * time.Second
	// jobLate is how long after its time a job still runs, as after a restart or once its runner is back; later than that
	// the run is recorded as failed.
	jobLate = 15 * time.Minute
	// jobWrite bounds storing a run's end, which outlives the connection that reported it.
	jobWrite = 10 * time.Second
)

// RunJobs ends the runs a restart cut off, then runs each switched-on job when it is due, sleeping until the soonest one
// or until a job is added or changed.
func (s *Service) RunJobs(ctx context.Context, logger *slog.Logger) {
	if s.jobs == nil {
		return
	}
	if err := s.EndLostJobRuns(ctx, s.now().UTC(), "the server restarted while it ran"); err != nil {
		logger.Warn("end the job runs a restart cut off", "error", err)
	}
	var pruned time.Time
	for {
		hourly := s.now().Sub(pruned) >= jobIdle
		if hourly {
			if err := s.replanJobs(ctx); err != nil {
				logger.Warn("plan the jobs again by the clock as it is", "error", err)
			}
		}
		wait, err := s.RunDueJobs(ctx)
		if err == nil && hourly {
			err = s.sweepJobRuns(ctx)
			pruned = s.now()
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("run jobs", "error", err)
			wait = jobRetry
		}
		if !wake.Sleep(ctx, wait, s.jobWake) {
			return
		}
	}
}

// replanJobs gives a job planned while the machine's clock ran ahead its next time by the clock as it is, or it would not run
// until that date came.
func (s *Service) replanJobs(ctx context.Context) error {
	now := s.now().UTC()
	all, err := s.jobs.DueJobs(ctx, now.AddDate(1000, 0, 0))
	if err != nil {
		return err
	}
	var errs []error
	for _, j := range all {
		if !j.plannedAhead(now) {
			continue
		}
		_, err := s.jobs.UpdateJob(ctx, j.ID, func(j *StackJob, _ bool) (*JobRun, []eventbus.OutboxEvent, error) {
			if !j.plannedAhead(now) {
				return nil, nil, ErrJobUnchanged
			}
			next, err := j.nextRun(now)
			j.NextRunAt = &next
			return nil, nil, err
		})
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			errs = append(errs, fmt.Errorf("job %s: %w", j.ID, err))
		}
	}
	return errors.Join(errs...)
}

// plannedAhead is whether j's next time is one its schedule would not give now. A clock set back a little is no reason to
// plan again, or a job that just ran would run twice.
func (j *StackJob) plannedAhead(now time.Time) bool {
	if !j.Enabled || j.NextRunAt == nil {
		return false
	}
	next, err := j.nextRun(now.Add(jobLate))
	return err == nil && j.NextRunAt.After(next)
}

// sweepJobRuns ends the runs whose runner never said how they ended, past the longest a run may take, and drops the ones
// past JobRunRetention.
func (s *Service) sweepJobRuns(ctx context.Context) error {
	now := s.now().UTC()
	if err := s.EndLostJobRuns(ctx, now.Add(-jobTimeout-shelljob.AnswerGrace), "the runner did not say how the command ended"); err != nil {
		return err
	}
	return s.jobs.PruneRuns(ctx, now.Add(-JobRunRetention))
}

// EndLostJobRuns fails the runs still going that started before at, saying why.
func (s *Service) EndLostJobRuns(ctx context.Context, at time.Time, why string) error {
	runs, err := s.jobs.RunningBefore(ctx, at)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range runs {
		errs = append(errs, s.finishJobRun(ctx, r, shelljob.End{Status: shelljob.Failed, Error: why}, ""))
	}
	return errors.Join(errs...)
}

// RunDueJobs starts every job due by now whose runner is connected, and returns how long until the next one is due or a
// waiting one has waited too long; a runner that connects wakes the loop for those.
func (s *Service) RunDueJobs(ctx context.Context) (time.Duration, error) {
	now := s.now().UTC()
	due, err := s.jobs.DueJobs(ctx, now)
	if err != nil {
		return 0, err
	}
	wait := jobIdle
	var errs []error
	for _, j := range due {
		waits, err := s.startJob(ctx, j, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", j.ID, err))
		}
		if waits {
			wait = min(wait, j.NextRunAt.Add(jobLate+time.Second).Sub(now))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return 0, err
	}
	next, ok, err := s.jobs.NextJobDue(ctx, now)
	if err != nil || !ok {
		return wait, err
	}
	return min(max(next.Sub(s.now()), 0), wait), nil
}

// startJob records a due job's run with the job's next time, then sends it to its machine's runner. One whose runner is
// away waits, which it answers, until jobLate has passed; then its run is recorded as failed. One of a stack that has not
// deployed on its new machine, of a branch copy that is asleep, or in an archived workspace, skips this time.
func (s *Service) startJob(ctx context.Context, read *StackJob, now time.Time) (waits bool, err error) {
	stack, err := s.stacks.GetByID(ctx, read.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get stack %s: %w", read.StackID, err)
	}
	moved, err := s.movedFrom(ctx, stack)
	if err != nil {
		return false, err
	}
	resting, err := s.resting(ctx, stack)
	if err != nil {
		return false, err
	}
	skip := moved != "" || resting || read.WorkspaceArchived
	online := s.jobRunner.Online(stack.Machine)
	if !skip && !online && now.Sub(*read.NextRunAt) <= jobLate {
		return true, nil
	}
	run, command, err := s.recordJobRun(ctx, stack, read.ID, now, skip)
	if err != nil || run == nil {
		return false, err
	}
	if !run.StartedAt.Before(now) {
		return false, s.sendJob(ctx, stack, run, command)
	}
	why := fmt.Sprintf("missed: no runner on %s was connected in the %d minutes after it was due", stack.Machine, int(jobLate.Minutes()))
	if online || run.StartedAt.Before(s.jobsFrom) {
		why = "missed: the server was not running when it was due"
	}
	return false, s.finishJobRun(ctx, run, shelljob.End{Status: shelljob.Failed, Error: why}, "")
}

// recordJobRun moves a due job on to its next time and records the run it starts with, and the command as it is now; nil
// when it is no longer due, when skip says so, or when its last run is still going. A run found past jobLate is recorded
// at the time it was due.
func (s *Service) recordJobRun(ctx context.Context, stack *Stack, jobID string, now time.Time, skip bool) (run *JobRun, command string, err error) {
	evt, err := s.jobsChanged(ctx, stack)
	if err != nil {
		return nil, "", err
	}
	_, err = s.jobs.UpdateJob(ctx, jobID, func(j *StackJob, running bool) (*JobRun, []eventbus.OutboxEvent, error) {
		run, command = nil, j.Command
		if !j.Enabled || j.NextRunAt == nil || j.NextRunAt.After(now) {
			return nil, nil, ErrJobUnchanged
		}
		due := *j.NextRunAt
		next, err := j.nextRun(now)
		if err != nil {
			return nil, nil, err
		}
		j.NextRunAt = &next
		if running || skip {
			return nil, []eventbus.OutboxEvent{evt}, nil
		}
		run = &JobRun{ID: ids.New(), StackID: j.StackID, JobID: j.ID, JobName: j.Name, Service: j.Service, Status: JobRunning, StartedAt: now}
		if now.Sub(due) > jobLate {
			run.StartedAt = due
		}
		return run, []eventbus.OutboxEvent{evt}, nil
	})
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, "", nil
	}
	return run, command, err
}

// sendJob hands a recorded run to the runner; one that cannot start ends at once, saying why.
func (s *Service) sendJob(ctx context.Context, stack *Stack, run *JobRun, command string) error {
	container, err := s.containerOf(ctx, stack, run.Service)
	if err == nil {
		err = stack.requireEnv() // its values could not be masked
	}
	if err == nil {
		sink := &jobSink{svc: s, run: run, ctx: context.WithoutCancel(ctx), mask: containerlog.EnvMask(stack.Env)}
		err = s.jobRunner.RunInContainer(ctx, containerIn(stack, container), shelljob.Run{ID: run.ID, Command: command, Timeout: jobTimeout}, sink)
	}
	if err == nil {
		return nil
	}
	return s.finishJobRun(ctx, run, shelljob.End{Status: shelljob.Failed, Error: jobStartError(err, stack.Machine)}, "")
}

// jobStartError is what a run that never reached its container says; anything a person cannot act on reads as the runner
// being away.
func jobStartError(err error, machine string) string {
	for _, said := range []error{apperrs.ErrConflict, apperrs.ErrNotFound, apperrs.ErrInvalid} {
		if errors.Is(err, said) {
			return strings.TrimPrefix(err.Error(), said.Error()+": ")
		}
	}
	return fmt.Sprintf("no runner on %s is connected", machine)
}

// finishJobRun stores how run ended and tells whoever follows the stack's jobs.
func (s *Service) finishJobRun(ctx context.Context, run *JobRun, end shelljob.End, output string) error {
	now := s.now().UTC()
	run.Status, run.Error, run.Output, run.EndedAt = JobFailed, end.Error, output, &now
	topic := TopicJobFailed
	if end.Status == shelljob.Succeeded {
		run.Status, topic = JobSucceeded, TopicJobSucceeded
	}
	// A command that was stopped, or never ran, has no exit code of its own.
	if end.Status == shelljob.Succeeded || (end.Status == shelljob.Failed && end.Error == "") {
		run.ExitCode, run.DurationMS = &end.ExitCode, now.Sub(run.StartedAt).Milliseconds()
	}
	if end.Status == shelljob.TimedOut {
		run.DurationMS = now.Sub(run.StartedAt).Milliseconds()
	}
	stack, err := s.stacks.GetByID(ctx, run.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get stack %s: %w", run.StackID, err)
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return err
	}
	return s.jobs.FinishRun(ctx, run, jobOutputsKept, eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: JobRunEvent{
		WorkspaceID: place.WorkspaceID, ProjectID: place.ProjectID, StackID: stack.ID, StackName: stack.Name, JobID: run.JobID,
		JobName: run.JobName, RunID: run.ID, Service: run.Service, ExitCode: run.ExitCode, Error: run.Error,
		StartedAt: run.StartedAt, DurationMS: run.DurationMS,
	}})
}

// stopJobRuns stops the commands of a deleted stack's jobs, which an adopted stack's containers would otherwise go on
// running; one that cannot be reached ends with its container or at its limit.
func (s *Service) stopJobRuns(ctx context.Context, runIDs []string) {
	for _, id := range runIDs {
		if err := s.jobRunner.StopRun(ctx, id); err != nil {
			logging.FromCtx(ctx).Warn("a deleted stack's job could not be stopped", "run_id", id, "error", err)
		}
	}
}

// jobSink keeps the end of one run's output and stores the run once it ends.
type jobSink struct {
	svc *Service
	run *JobRun
	//nolint:containedctx // the run outlives the pass that started it, and its end arrives on the runner's connection
	ctx context.Context
	// mask hides the stack's env values, as its logs do.
	mask *containerlog.Mask

	mu    sync.Mutex
	lines []string
}

func (j *jobSink) Output(lines []containerlog.Line) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, l := range lines {
		j.lines = append(j.lines, j.mask.Line(l.Line))
	}
	if over := len(j.lines) - jobOutputLines; over > 0 {
		j.lines = j.lines[over:]
	}
}

func (j *jobSink) Done(end shelljob.End) {
	j.mu.Lock()
	output := hideCredential(j.mask.Replace(strings.Join(j.lines, "\n")))
	j.mu.Unlock()
	end.Error = hideCredential(j.mask.Replace(end.Error))
	ctx, cancel := context.WithTimeout(j.ctx, jobWrite)
	defer cancel()
	// A run whose end is lost here is ended by sweepJobRuns.
	if err := j.svc.finishJobRun(ctx, j.run, end, tailBytes(output, jobOutputBytes)); err != nil {
		logging.FromCtx(j.ctx).Warn("a job's run could not be stored", "run_id", j.run.ID, "error", err)
	}
}

// tailBytes is the last limit bytes of s, whole lines unless one line alone is longer.
func tailBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	s = s[len(s)-limit:]
	if _, rest, ok := strings.Cut(s, "\n"); ok {
		return rest
	}
	return strings.ToValidUTF8(s, "")
}
