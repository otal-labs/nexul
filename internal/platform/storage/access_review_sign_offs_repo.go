package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

func (r *UsersRepo) AddAccessReviewSignOff(ctx context.Context, id, userID string, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).AddAccessReviewSignOff(ctx, sqlcgen.AddAccessReviewSignOffParams{ID: id, UserID: userID, SignedOffAt: at.Unix()}); err != nil {
			return fmt.Errorf("add access review sign-off: %w", classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *UsersRepo) AccessReviewSignOffs(ctx context.Context, w paging.Window) ([]auth.AccessReviewSignOff, int, error) {
	rows, err := r.q.ListAccessReviewSignOffs(ctx, sqlcgen.ListAccessReviewSignOffsParams{Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list access review sign-offs: %w", err)
	}
	total, err := r.q.CountAccessReviewSignOffs(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count access review sign-offs: %w", err)
	}
	out := make([]auth.AccessReviewSignOff, len(rows))
	for i, row := range rows {
		out[i] = auth.AccessReviewSignOff{
			ID: row.ID, SignedOffBy: auth.AccessReviewMaker{ID: row.UserID, Login: row.Login, Name: row.Name}, SignedOffAt: time.Unix(row.SignedOffAt, 0).UTC(),
		}
	}
	return out, int(total), nil
}

func (r *UsersRepo) AccessReviewReminder(ctx context.Context) (sentThrough time.Time, on bool, err error) {
	at, err := r.q.GetAccessReviewReminder(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("get access review reminder: %w", err)
	}
	return time.Unix(at, 0).UTC(), true, nil
}

func (r *UsersRepo) SetAccessReviewReminder(ctx context.Context, on bool, from time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		set := func() error { return q.AddAccessReviewReminder(ctx, from.Unix()) }
		if !on {
			set = func() error { return q.DeleteAccessReviewReminder(ctx) }
		}
		if err := set(); err != nil {
			return fmt.Errorf("set access review reminder: %w", classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *UsersRepo) RemindAccessReview(ctx context.Context, month time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkAccessReviewReminder(ctx, month.Unix())
		if err != nil {
			return fmt.Errorf("mark access review reminder: %w", err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}
