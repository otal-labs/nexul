package exports

import "time"

// SetPageSize and SetClock let a test page small and move time on.
func SetPageSize(s *Service, n int) { s.pageSize = n }

func SetClock(s *Service, now func() time.Time) { s.now = now }

func SetFreeSpace(s *Service, free func(string) (uint64, error)) { s.free = free }
