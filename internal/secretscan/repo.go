package secretscan

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Repo stores the scans and their findings; every write that changes what a reader sees carries its event.
type Repo interface {
	// GetSetting is ErrNotFound for a repository nobody turned the scan on for.
	GetSetting(ctx context.Context, owner, repo string) (Setting, error)
	ListSettings(ctx context.Context, projectID string) ([]Setting, error)
	PutSetting(ctx context.Context, s Setting, by string, at time.Time, ev eventbus.OutboxEvent) error
	// Record stores each finding not stored yet for its repository, commit, file, line and kind, marks the push read,
	// and writes ev with its count when one is new; it returns the new ones.
	Record(ctx context.Context, s Setting, commit string, at time.Time, found []Finding, ev func(fresh []Finding) eventbus.OutboxEvent) ([]Finding, error)
	// Skip counts a push or files not read, and why.
	Skip(ctx context.Context, owner, repo, reason string) error
	// Findings pages a repository's findings, newest first; dismissed ones only when asked.
	Findings(ctx context.Context, projectID, owner, repo string, dismissed bool, w paging.Window) ([]Finding, int, error)
	// OpenCounts is how many findings wait per owner/name in a project.
	OpenCounts(ctx context.Context, projectID string) (map[string]int, error)
	GetFinding(ctx context.Context, id string) (Finding, error)
	// SetDismissal sets or, with nil, clears a finding's dismissal.
	SetDismissal(ctx context.Context, id string, d *Dismissal, ev eventbus.OutboxEvent) error
}
