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

func (r *EmailRepo) MissedOptedIn(ctx context.Context) ([]email.StoredPreference, error) {
	rows, err := r.q.ListMissedMailOptedIn(ctx)
	if err != nil {
		return nil, fmt.Errorf("list missed mail opted in: %w", err)
	}
	out := make([]email.StoredPreference, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStoredPreference(row))
	}
	return out, nil
}

func (r *EmailRepo) MissedItems(ctx context.Context, p email.StoredPreference, scope email.Scope, limit int) ([]email.Item, error) {
	rows, err := r.q.ListMissedMailItems(ctx, sqlcgen.ListMissedMailItemsParams{
		UserID: p.UserID, After: p.MailedThrough.Unix(), Level: string(p.Level),
		WorkspaceIds: idsJSON(scope.WorkspaceIDs), ProjectIds: idsJSON(scope.ProjectIDs), PageLimit: int64(limit),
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

func (r *EmailRepo) Unsubscribe(ctx context.Context, p email.StoredPreference, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.UpsertEmailPreference(ctx, sqlcgen.UpsertEmailPreferenceParams{
			UserID: p.UserID, Address: p.Address, Level: string(p.Level), MailedThrough: p.MailedThrough.Unix(),
			UnsubscribeToken: p.UnsubscribeToken, UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("turn missed mail off: %w", err)
		}
		if err := q.AddEmailUnsubscribed(ctx, sqlcgen.AddEmailUnsubscribedParams{Address: p.Address, At: at.Unix()}); err != nil {
			return fmt.Errorf("keep unsubscribed address: %w", err)
		}
		return nil
	})
}

func (r *EmailRepo) Unsubscribed(ctx context.Context, address string) (bool, error) {
	n, err := r.q.IsEmailUnsubscribed(ctx, address)
	if err != nil {
		return false, fmt.Errorf("read unsubscribed address: %w", err)
	}
	return n > 0, nil
}

func (r *EmailRepo) MarkMailed(ctx context.Context, userID string, through time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailMailedThrough(ctx, sqlcgen.SetEmailMailedThroughParams{Through: through.Unix(), UserID: userID}); err != nil {
			return fmt.Errorf("mark missed mail sent: %w", err)
		}
		return nil
	})
}

// Delivered writes one mail event to the outbox and keeps or clears the last failure, in one transaction.
func (r *EmailRepo) Delivered(ctx context.Context, ev eventbus.OutboxEvent, failure string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailFailure(ctx, sqlcgen.SetEmailFailureParams{At: at.Unix(), LastError: failure}); err != nil {
			return fmt.Errorf("keep mail failure: %w", err)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

// Failure is the last send's error and when, empty once a send went.
func (r *EmailRepo) Failure(ctx context.Context) (string, time.Time, error) {
	row, err := r.q.GetEmailFailure(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("get mail failure: %w", err)
	}
	return row.LastError, time.Unix(row.LastErrorAt, 0).UTC(), nil
}

func toStoredPreference(row sqlcgen.EmailPreference) email.StoredPreference {
	return email.StoredPreference{
		UserID: row.UserID, Address: row.Address, Level: email.Level(row.Level), MailedThrough: time.Unix(row.MailedThrough, 0).UTC(),
		UnsubscribeToken: row.UnsubscribeToken,
	}
}
