package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ email.Repo = (*EmailRepo)(nil)

// EmailRepo stores the mail switch and each person's missed-item mail.
type EmailRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Enabled is false until someone turns mail on.
func (r *EmailRepo) Enabled(ctx context.Context) (bool, error) {
	on, err := r.q.GetEmailEnabled(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get email switch: %w", err)
	}
	return on != 0, nil
}

func (r *EmailRepo) SetEnabled(ctx context.Context, on bool, by string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetEmailEnabled(ctx, sqlcgen.SetEmailEnabledParams{Enabled: boolToInt(on), UpdatedBy: by, UpdatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("set email switch: %w", err)
		}
		return nil
	})
}

func (r *EmailRepo) Preference(ctx context.Context, userID string) (email.StoredPreference, error) {
	row, err := r.q.GetEmailPreference(ctx, userID)
	if err != nil {
		return email.StoredPreference{}, fmt.Errorf("get email preference: %w", notFoundIfNoRows(err))
	}
	return toStoredPreference(row), nil
}

func (r *EmailRepo) PreferenceByToken(ctx context.Context, token string) (email.StoredPreference, error) {
	row, err := r.q.GetEmailPreferenceByToken(ctx, token)
	if err != nil {
		return email.StoredPreference{}, fmt.Errorf("get email preference by token: %w", notFoundIfNoRows(err))
	}
	return toStoredPreference(row), nil
}

func (r *EmailRepo) SavePreference(ctx context.Context, p email.StoredPreference, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertEmailPreference(ctx, sqlcgen.UpsertEmailPreferenceParams{
			UserID: p.UserID, Address: p.Address, Level: string(p.Level), MailedThrough: p.MailedThrough.Unix(),
			UnsubscribeToken: p.UnsubscribeToken, UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save email preference: %w", classifyWriteErr(err))
		}
		return nil
	})
}

func (r *EmailRepo) MissedDue(ctx context.Context) ([]email.Due, error) {
	rows, err := r.q.ListMissedMailDue(ctx)
	if err != nil {
		return nil, fmt.Errorf("list missed mail due: %w", err)
	}
	out := make([]email.Due, 0, len(rows))
	for _, row := range rows {
		out = append(out, email.Due{
			StoredPreference: email.StoredPreference{
				UserID: row.UserID, Address: row.Address, Level: email.Level(row.Level), MailedThrough: time.Unix(row.MailedThrough, 0).UTC(),
				UnsubscribeToken: row.UnsubscribeToken,
			},
			Oldest: time.Unix(row.Oldest, 0).UTC(),
		})
	}
	return out, nil
}

func (r *EmailRepo) MissedItems(ctx context.Context, p email.StoredPreference, limit int) ([]email.Item, error) {
	rows, err := r.q.ListMissedMailItems(ctx, sqlcgen.ListMissedMailItemsParams{
		UserID: p.UserID, After: p.MailedThrough.Unix(), Level: string(p.Level), PageLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list missed mail items: %w", err)
	}
	out := make([]email.Item, 0, len(rows))
	for _, row := range rows {
		out = append(out, email.Item{
			ID: row.ID, Kind: row.Kind, Title: row.SubjectTitle, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
			WorkspaceSlug: row.WorkspaceSlug, WorkspaceName: row.WorkspaceName,
		})
	}
	return out, nil
}

func (r *EmailRepo) MarkMailed(ctx context.Context, userID string, through time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailMailedThrough(ctx, sqlcgen.SetEmailMailedThroughParams{Through: through.Unix(), UserID: userID}); err != nil {
			return fmt.Errorf("mark missed mail sent: %w", err)
		}
		return nil
	})
}

// Record writes one mail event to the outbox.
func (r *EmailRepo) Record(ctx context.Context, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func toStoredPreference(row sqlcgen.EmailPreference) email.StoredPreference {
	return email.StoredPreference{
		UserID: row.UserID, Address: row.Address, Level: email.Level(row.Level), MailedThrough: time.Unix(row.MailedThrough, 0).UTC(),
		UnsubscribeToken: row.UnsubscribeToken,
	}
}
