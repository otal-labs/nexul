package deploy

import (
	"net/http"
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
