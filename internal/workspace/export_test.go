package workspace

import "time"

// SetNotificationClock lets a test over real SQLite in workspace_test move the notifier's time.
func SetNotificationClock(s *NotificationService, now func() time.Time) { s.now = now }
