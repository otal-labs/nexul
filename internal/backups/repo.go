package backups

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Repo stores the instance's one backup setting and its backup rows; implemented in internal/platform/storage.
type Repo interface {
	SettingsRepo
	RowsRepo
	// Emit writes events that belong to no row, such as a restore's.
	Emit(ctx context.Context, evts ...eventbus.OutboxEvent) error
}

// SettingsRepo is the one backup setting.
type SettingsRepo interface {
	// Settings returns the zero Settings when the instance has none.
	Settings(ctx context.Context) (Settings, error)
	SetSettings(ctx context.Context, s Settings, evts ...eventbus.OutboxEvent) error
	// Forget deletes the settings and every row; the bucket's objects are not touched.
	Forget(ctx context.Context, evts ...eventbus.OutboxEvent) error
	ProposalRepo
}

// ProposalRepo is the one change to the settings waiting for a person.
type ProposalRepo interface {
	// Proposal returns nil when none waits.
	Proposal(ctx context.Context) (*Proposal, error)
	// Propose replaces the one waiting.
	Propose(ctx context.Context, p Proposal, evts ...eventbus.OutboxEvent) error
	// Approve stores s and drops the proposal in one transaction.
	Approve(ctx context.Context, s Settings, evts ...eventbus.OutboxEvent) error
	Dismiss(ctx context.Context, evts ...eventbus.OutboxEvent) error
}

// RowsRepo is the backup rows.
type RowsRepo interface {
	// Insert refuses a name already taken as ErrConflict.
	Insert(ctx context.Context, b Backup, evts ...eventbus.OutboxEvent) error
	Update(ctx context.Context, b Backup, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (Backup, error)
	// Page returns the window's rows, newest first, and how many there are.
	Page(ctx context.Context, w paging.Window) ([]Backup, int, error)
	All(ctx context.Context) ([]Backup, error)
	// StartedBetween reports whether a backup this instance made started from since until until, both included.
	StartedBetween(ctx context.Context, since, until time.Time) (bool, error)
	Delete(ctx context.Context, id string) error
}

// Files is the database's side of a backup and a restore; implemented in internal/platform/storage.
type Files interface {
	// Snapshot writes a consistent copy of the live database to a scratch file and checks it.
	Snapshot(ctx context.Context) (Copy, error)
	// DownloadPath is the scratch file a copy fetched for a restore is written to.
	DownloadPath() string
	// Check opens the copy at path and runs SQLite's integrity check; a schema this server does not know is refused.
	Check(ctx context.Context, path string) (Copy, error)
	// Stage puts the checked copy at path where the next start swaps it in for the live database.
	Stage(ctx context.Context, path string, req RestoreRequest) error
	// Discard removes a scratch file; one already gone is not an error.
	Discard(path string)
	// Sweep removes the scratch files a server stopped mid-backup or mid-restore left behind.
	Sweep()
}

// Bucket is the destination's backups, under the settings' prefix.
type Bucket interface {
	// Put uploads the file at path as name, with its checksum beside it.
	Put(ctx context.Context, name, path, sha256 string) error
	// Get writes the object to path and returns the checksum stored with it, empty when it carries none.
	Get(ctx context.Context, name, path string) (string, error)
	// List returns every object in the prefix that is named like a backup.
	List(ctx context.Context) ([]Object, error)
	Delete(ctx context.Context, name string) error
}
