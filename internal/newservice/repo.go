package newservice

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo keeps the runs; every write stores its event in the same transaction.
type Repo interface {
	// Create also drops the person's finished runs in the project, which nothing lists.
	Create(ctx context.Context, r Run, ev eventbus.OutboxEvent) error
	// Get is ErrNotFound for a run that is not there.
	Get(ctx context.Context, id string) (Run, error)
	// ListUnfinished is userID's runs in the project with a step left, newest first.
	ListUnfinished(ctx context.Context, projectID, userID string, limit int) ([]Run, error)
	// Save stores the steps and AskedAt.
	Save(ctx context.Context, r Run, ev eventbus.OutboxEvent) error
	Delete(ctx context.Context, id string, ev eventbus.OutboxEvent) error
}
