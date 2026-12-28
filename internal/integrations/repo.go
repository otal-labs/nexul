package integrations

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// InstallStore persists installs; Revoke sets revoked_at, so every token of the install stops authenticating.
type InstallStore interface {
	// Create writes the install with its first tokens, which are shown to nobody again, and evts.
	Create(ctx context.Context, install *Install, tokens []*IntegrationToken, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Install, error)
	List(ctx context.Context) ([]*Install, error)
	// ListFailed returns at most limit working installs with failed deliveries.
	ListFailed(ctx context.Context, limit int) ([]FailedInstall, error)
	// SetScopes replaces what a working install holds, writing evt with it; a revoked one is ErrNotFound.
	SetScopes(ctx context.Context, id string, scopes []Scope, evt eventbus.OutboxEvent) error
	Revoke(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}

// TokenStore persists scoped tokens; only the SHA-256 hash is stored, the raw value is returned once at mint time.
type TokenStore interface {
	GetByHash(ctx context.Context, hash string) (*IntegrationToken, error)
	RevokeByInstall(ctx context.Context, installID string) error
	TouchLastUsed(ctx context.Context, id string) error
}

// SubscriptionStore persists per-topic webhook subscriptions (ADR 0043).
type SubscriptionStore interface {
	Add(ctx context.Context, sub Subscription, evts ...eventbus.OutboxEvent) error
	Remove(ctx context.Context, installID, topic string, evts ...eventbus.OutboxEvent) error
	ListByInstall(ctx context.Context, installID string) ([]Subscription, error)
	ListByTopic(ctx context.Context, topic string) ([]Subscription, error)
}

// DeliveryStore persists deliveries: Create enqueues idempotently, Due returns rows to POST, Mark* updates state.
type DeliveryStore interface {
	Create(ctx context.Context, d *Delivery) error
	// Due and NextAttempt leave out the installs in except, whose rows are being sent.
	Due(ctx context.Context, limit int, now int64, except []string) ([]*Delivery, error)
	// NextAttempt is when the earliest row Due would read comes due, false when none waits.
	NextAttempt(ctx context.Context, except []string) (time.Time, bool, error)
	MarkDelivered(ctx context.Context, id string, at int64) error
	// MarkFailed and MarkDead keep why, which the Owner reads on the integration's deliveries.
	MarkFailed(ctx context.Context, id string, attempts int, nextAttemptAt int64, why string) error
	MarkDead(ctx context.Context, id string, why string) error
	// RetryDead makes an install's failed deliveries due at now with a fresh budget of attempts, but none that was refused,
	// and records evt when there was one; it says how many.
	RetryDead(ctx context.Context, installID string, now int64, evt eventbus.OutboxEvent) (int, error)
	ListByInstall(ctx context.Context, installID string) ([]*Delivery, error)
}

// SchemaStore persists the published event-schema catalog (ADR 0044).
type SchemaStore interface {
	// Publish stores the entries in one write; a version already stored stays as it is.
	Publish(ctx context.Context, entries ...SchemaEntry) error
	Catalog(ctx context.Context) ([]SchemaEntry, error)
}

// AuditStore persists audit-log rows (who did what with which token).
type AuditStore interface {
	Append(ctx context.Context, entry AuditEntry) error
	List(ctx context.Context, limit int) ([]AuditEntry, error)
	// ListComputerActivity returns the newest limit actions on people's computers.
	ListComputerActivity(ctx context.Context, limit int) ([]ComputerActivity, error)
	// DeleteBefore deletes at most limit rows created before before, returning how many it deleted; the chain loses
	// only its oldest rows, the last of them kept as its checkpoint.
	DeleteBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	// ReadAuditChain calls read with the chain as one read transaction sees it, so a purge committing meanwhile can
	// never show as a gap.
	ReadAuditChain(ctx context.Context, read func(ChainSnapshot) error) error
}

// ChainSnapshot reads the audit chain inside one read transaction.
type ChainSnapshot interface {
	// Checkpoint is the last row the purge took off the chain, or nil.
	Checkpoint() (*ChainLink, error)
	// Page returns up to limit chained rows from fromSeq on, in chain order.
	Page(fromSeq int64, limit int) ([]ChainRow, error)
	// Unchained counts the audit rows written before the chain began.
	Unchained() (int64, error)
}

// EventRetentionStore deletes what the event pipeline no longer needs; each call removes at most limit rows.
type EventRetentionStore interface {
	// DeleteProcessedBefore leaves the receipts of an event whose outbox row is unpublished or has a dead letter.
	DeleteProcessedBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	// DeleteOutboxBefore leaves unpublished rows, rows an enabled automation has not yet read, and rows created since
	// replayable that have a dead letter.
	DeleteOutboxBefore(ctx context.Context, before, replayable time.Time, limit int) (int64, error)
	// DeleteDeliveriesBefore leaves a delivery to an installed integration that is still being tried.
	DeleteDeliveriesBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteDeployLogBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteErrorGroupsBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	// DeleteTrashedDocsBefore deletes for good the docs moved to the trash before before, publishing doc.deleted for each.
	DeleteTrashedDocsBefore(ctx context.Context, before time.Time, limit int) (int64, error)
}
