package attachments

import (
	"context"
	"time"
)

// Repo is the consumer-side persistence contract for attachments.
type Repo interface {
	Create(ctx context.Context, a *Attachment) error
	// GetByID returns the attachment with its bytes.
	GetByID(ctx context.Context, id string) (*Attachment, error)
	// ListByOwner returns an owner's attachments oldest first, without bytes.
	ListByOwner(ctx context.Context, owner Owner) ([]*Attachment, error)
	Delete(ctx context.Context, id string) error
	// ServerFilesSince sums the bytes of a conversation's files no person uploaded, stored since then.
	ServerFilesSince(ctx context.Context, conversationID string, since time.Time) (int64, error)
}
