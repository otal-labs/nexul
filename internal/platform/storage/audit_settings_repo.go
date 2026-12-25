package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ auditlog.Repo = (*AuditSettingsRepo)(nil)

// AuditSettingsRepo stores the audit log's one setting, its stream secret sealed.
type AuditSettingsRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// Get returns the zero Settings when the instance has none, and the stream off while its secret is lost.
func (r *AuditSettingsRepo) Get(ctx context.Context) (auditlog.Settings, error) {
	row, err := r.q.GetAuditSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return auditlog.Settings{}, nil
	}
	if err != nil {
		return auditlog.Settings{}, fmt.Errorf("get audit settings: %w", err)
	}
	st := auditlog.Settings{
		RetentionDays: int(row.RetentionDays), StreamURL: row.StreamUrl, StreamEnabled: row.StreamEnabled != 0,
		UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	secret, lost, err := openOrLost(ctx, r.encKey, row.StreamSecret, "the audit stream's secret")
	if err != nil {
		return auditlog.Settings{}, err
	}
	// Without its secret the stream could send no row the receiver takes.
	st.StreamSecret, st.SecretLost, st.StreamEnabled = secret, lost, st.StreamEnabled && !lost
	return st, nil
}

// Set replaces the settings, with its events in the same transaction. A lost secret stays as it is stored, with its switch.
func (r *AuditSettingsRepo) Set(ctx context.Context, s auditlog.Settings, evts ...eventbus.OutboxEvent) error {
	sealed := ""
	if s.StreamSecret != "" {
		var err error
		if sealed, err = crypto.Encrypt(r.encKey, []byte(s.StreamSecret)); err != nil {
			return fmt.Errorf("encrypt audit stream secret: %w", err)
		}
	}
	next := sqlcgen.SetAuditSettingsParams{
		RetentionDays: int64(s.RetentionDays), StreamUrl: s.StreamURL, StreamSecret: sealed, StreamEnabled: boolToInt(s.StreamEnabled),
		UpdatedBy: s.UpdatedBy, UpdatedAt: s.UpdatedAt.Unix(),
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if s.SecretLost {
			row, err := q.GetAuditSettings(ctx)
			if err != nil {
				return fmt.Errorf("get audit settings: %w", err)
			}
			next.StreamSecret, next.StreamEnabled = row.StreamSecret, row.StreamEnabled
		}
		if err := q.SetAuditSettings(ctx, next); err != nil {
			return fmt.Errorf("set audit settings: %w", err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Delete removes the settings, with its events in the same transaction.
func (r *AuditSettingsRepo) Delete(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteAuditSettings(ctx); err != nil {
			return fmt.Errorf("delete audit settings: %w", err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}
