package chat

import "time"

// SetNow pins the service's clock for the tests outside the package.
func (s *Service) SetNow(now func() time.Time) { s.now = now }

// OpenThreads is a thread gate that refuses no ticket or project, for the tests outside the package.
type OpenThreads = fakeThreads
