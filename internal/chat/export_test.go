package chat

import "time"

// SetNow pins the service's clock for the tests outside the package.
func (s *Service) SetNow(now func() time.Time) { s.now = now }
