package exports

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Repo persists exports; writes carry outbox events in the same transaction.
type Repo interface {
	// Create is ErrConflict when the workspace already has an export queued.
	Create(ctx context.Context, e *Export) error
	Get(ctx context.Context, id string) (*Export, error)
	// ListByWorkspace is the workspace's exports, newest first.
	ListByWorkspace(ctx context.Context, workspaceID string, limit int) ([]*Export, error)
	// Live is every export queued or completed, oldest first: what the loop writes or expires.
	Live(ctx context.Context) ([]*Export, error)
	// Move writes e's state, counts, size, error and expiry while the stored state is still from, and reports whether it did.
	Move(ctx context.Context, e *Export, from State, evts ...eventbus.OutboxEvent) (bool, error)
}

// Reader pages one project's records; each page is one bounded statement plus one per side table, never a whole table.
type Reader interface {
	Project(ctx context.Context, id string) (Project, error)
	// Tickets is the next page of the project's tickets with their labels, links and people's names.
	Tickets(ctx context.Context, projectID string, after Cursor, n int) ([]Ticket, Cursor, error)
	// Comments is the next page of the messages in the named ticket threads.
	Comments(ctx context.Context, conversationIDs []string, after Cursor, n int) ([]Comment, Cursor, error)
	// Docs is the next page of the project's live docs that read reaches.
	Docs(ctx context.Context, projectID string, read permissions.DocReach, after Cursor, n int) ([]Doc, Cursor, error)
	Folders(ctx context.Context, projectID string) ([]Folder, error)
	// Files lists, without their bytes, the attachments on the tickets, docs and threads named.
	Files(ctx context.Context, ticketIDs, docIDs, conversationIDs []string) ([]File, error)
	// FileData reads one attachment's bytes, so only one file is ever held.
	FileData(ctx context.Context, id string) ([]byte, error)
}

// Gate answers what the person exporting may read.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	DocsWith(ctx context.Context, userID, projectID string, action permissions.Action) (permissions.DocReach, error)
}
