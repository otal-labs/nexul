package deploy

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// SetClock lets a test over real SQLite in deploy_test move the service's time.
func SetClock(s *Service, now func() time.Time) { s.now = now }

// WaitForSleeps waits until every stop and start asked of a runner has been answered and taken.
func (s *Service) WaitForSleeps() { s.sleeps.work.Wait() }

// Woken reports, and takes, a pending wake of the check scheduler.
func Woken(s *Service) bool {
	select {
	case <-s.checkWake:
		return true
	default:
		return false
	}
}

// SignProbe adds what a probe's context proves, as the real prober does.
func SignProbe(req *http.Request) { signProbe(req) }

// DatabasesWoken reports, and takes, a pending wake of the nightly loop.
func DatabasesWoken(s *Service) bool {
	select {
	case <-s.databases.wake:
		return true
	default:
		return false
	}
}

// WaitForDatabases waits until every dump and restore that was started has ended.
func WaitForDatabases(s *Service) { s.databases.work.Wait() }

// RunDueScans starts what is due and waits until it has ended.
func (s *Service) RunDueScans(ctx context.Context) error {
	var going sync.WaitGroup
	defer going.Wait()
	_, err := s.startDueScans(ctx, &going)
	return err
}

// WaitForLeftCopies returns once every stop of a left copy that is under way has ended.
func (s *Service) WaitForLeftCopies() { s.left.work.Wait() }
