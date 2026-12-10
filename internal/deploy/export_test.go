package deploy

import "time"

// SetClock lets a test over real SQLite in deploy_test move the service's time.
func SetClock(s *Service, now func() time.Time) { s.now = now }

// Woken reports, and takes, a pending wake of the check scheduler.
func Woken(s *Service) bool {
	select {
	case <-s.checkWake:
		return true
	default:
		return false
	}
}
