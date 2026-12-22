package runner

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// jobStop is how a cancel reaches a running job. Until the job takes the old version down a cancel ends its context;
// after that stopping halfway would leave nothing serving, so the job goes on and its result says what does (ADR 0206).
type jobStop struct {
	end context.CancelFunc

	mu sync.Mutex
	// stopped is a cancel that ended the job; tookOver is the job past that point, and late a cancel after it.
	stopped, tookOver, late bool
}

type jobStopKey struct{}

func withJobStop(ctx context.Context) (context.Context, *jobStop) {
	ctx, end := context.WithCancel(ctx)
	s := &jobStop{end: end}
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

// stop is a cancel.
func (s *jobStop) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tookOver {
		s.late = true
		return
	}
	s.stopped = true
	s.end()
}

// kill ends the job wherever it is, for a stack whose containers go anyway.
func (s *jobStop) kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped, s.late = true, false
	s.end()
}

// answer is what goes out for a deploy_result: a stopped job failed because it was cancelled, whatever error that left, and
// a cancel that came too late is said in the deploy's log first.
func (s *jobStop) answer(result Frame) []Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped && result.Status == DeployStatusFailed {
		result.Error = DeployErrorCancelled
	}
	if !s.late {
		return []Frame{result}
	}
	line := "the cancel came too late: the new version had taken over, and goes on serving\n"
	if result.Status == DeployStatusFailed {
		line = "the cancel came too late: the old version was already down\n"
	}
	return []Frame{{Type: FrameDeployLog, ID: result.ID, Phase: LogPhaseDeploy, Log: line, TS: time.Now().UnixMilli()}, result}
}

func (s *jobStop) wasStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}
