package gitprovider

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
)

// HostDelivery is a recorded git.provider_event whose connected host is still to be asked about it.
type HostDelivery struct {
	EventID     string
	Host        string
	RepoID      int64
	Attempts    int
	NextAttempt time.Time
}

// HostQueue keeps those deliveries through a restart, a repository's own in the order they came.
type HostQueue interface {
	Add(ctx context.Context, d HostDelivery) error
	// BranchWaits reports whether a push or a deleted branch of the repository waits: one that came later must not pass it.
	BranchWaits(ctx context.Context, host string, repoID int64) (bool, error)
	Next(ctx context.Context) ([]HostDelivery, error)
	Payload(ctx context.Context, eventID string) ([]byte, error)
	Postpone(ctx context.Context, d HostDelivery) error
	Finish(ctx context.Context, eventID string, failed *deadletter.DeadLetter) error
}
