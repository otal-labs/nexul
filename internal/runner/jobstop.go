package runner

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const (
	// commandLimit is how long one command may take once the old version is down. A healthy one can be slow: a compose too old
	// for the pull before it pulls inside `up`, and `up` waits out a depends_on that runs a long migration. A second cancel
	// frees a runner that hangs, so this is only for a machine nobody watches.
	commandLimit = 3 * time.Hour
	// cancelAgain is how soon after a cancel another is the same one: a double click, or an event delivered twice.
	cancelAgain = 2 * time.Second

	servesUnknown = "after the old version went down: what serves is unknown until the machine's next report"
	endedLate     = "cancelled twice, the second time " + servesUnknown
)

// jobStop is how a cancel reaches a running job. Until the job takes the old version down a cancel ends its context;
// after that stopping halfway could leave nothing serving, so the job goes on and its result says what does (ADR 0206).
// Only a second cancel, or a command that hangs, ends it then.
type jobStop struct {
	end context.CancelFunc
	// say adds a line to the deploy's log; it must not block.
	say func(line string)

	mu       sync.Mutex
	tookOver bool
	// late is when the first cancel after tookOver came.
	late time.Time
	// reason is why the job was ended, which its failed result says instead of the error that left.
	reason string
}

type jobStopKey struct{}

func withJobStop(ctx context.Context) (context.Context, *jobStop) {
	ctx, end := context.WithCancel(ctx)
	s := &jobStop{end: end, say: func(string) {}}
	return context.WithValue(ctx, jobStopKey{}, s), s
}

// takeOver marks that the job is about to take the old version down. It fails when the job was stopped before.
func takeOver(ctx context.Context) error {
	s, ok := ctx.Value(jobStopKey{}).(*jobStop)
	if ok {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("cancelled: %w", err)
	}
	if ok {
		s.tookOver = true
	}
	return nil
}

// bounded ends the whole job when one of its commands hangs after takeOver: a cancel no longer would, and the job holds
// its machine's runner.
func bounded(cmd CommandRunner) CommandRunner {
	return func(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
		s, ok := ctx.Value(jobStopKey{}).(*jobStop)
		if !ok || !s.pastSwitch() {
			return cmd(ctx, dir, logf, name, args...)
		}
		limited, cancel := context.WithTimeout(ctx, commandLimit)
		defer cancel()
		err := cmd(limited, dir, logf, name, args...)
		if limited.Err() != nil && ctx.Err() == nil {
			s.endAs(fmt.Sprintf("%s did not answer for %s %s", name, commandLimit, servesUnknown))
		}
		return err
	}
}

func (s *jobStop) pastSwitch() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tookOver
}

// stop is a cancel.
func (s *jobStop) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tookOver {
		s.endLocked(DeployErrorCancelled)
		return
	}
	if s.late.IsZero() {
		s.late = time.Now()
		s.say("the cancel came too late to keep the old version, so the deploy goes on; cancel again to end it anyway\n")
		return
	}
	if time.Since(s.late) >= cancelAgain {
		s.endLocked(endedLate)
	}
}

// supersede makes way for the runner's next job, which waits for this one when it is past its switch.
func (s *jobStop) supersede() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tookOver {
		s.endLocked(DeployErrorCancelled)
	}
}

// endAs ends the job wherever it is.
func (s *jobStop) endAs(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endLocked(reason)
}

func (s *jobStop) endLocked(reason string) {
	if s.reason == "" {
		s.reason = reason
	}
	s.end()
}

// answer is what goes out for a deploy_result: a job that was ended failed for that reason, whatever error it left, and
// what became of a cancel that came too late is said in the deploy's log first. One that failed before it took the old version
// down says that too.
func (s *jobStop) answer(result Frame) []Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := result.Status == DeployStatusFailed
	result.OldServes = failed && !s.tookOver
	if failed && s.reason != "" {
		result.Error = s.reason
	}
	line := s.lastLine(failed)
	if line == "" {
		return []Frame{result}
	}
	return []Frame{deployLine(result.ID, line), result}
}

func (s *jobStop) lastLine(failed bool) string {
	if failed && s.reason == DeployErrorCancelled {
		return ""
	}
	if failed && s.reason != "" {
		return s.reason + "\n"
	}
	if s.late.IsZero() {
		return ""
	}
	if failed {
		return "the cancel came too late, and the deploy failed by itself\n"
	}
	return "the cancel came too late: the new version had taken over, and goes on serving\n"
}

func deployLine(id, line string) Frame {
	return Frame{Type: FrameDeployLog, ID: id, Phase: LogPhaseDeploy, Log: line, TS: time.Now().UnixMilli()}
}

func (s *jobStop) wasEnded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason != ""
}
