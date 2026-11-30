package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

type DeadLettersRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Put satisfies deadletter.Storer directly (no adapter layer): the dead
// letter shape is owned by the deadletter package, this repo just persists it.
func (r *DeadLettersRepo) Put(ctx context.Context, d deadletter.DeadLetter) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).PutDeadLetter(ctx, sqlcgen.PutDeadLetterParams{
			ID:       d.ID,
			Topic:    d.Topic,
			Payload:  d.Payload,
			Error:    d.Error,
			Attempts: int64(d.Attempts),
		})
		if err != nil {
			return fmt.Errorf("put dead letter %s: %w", d.ID, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *DeadLettersRepo) Get(ctx context.Context, id string) (*deadletter.DeadLetter, error) {
	row, err := r.q.GetDeadLetter(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get dead letter %s: %w", id, notFoundIfNoRows(err))
	}
	return toDeadLetter(row), nil
}

func (r *DeadLettersRepo) List(ctx context.Context, limit, offset int) ([]deadletter.DeadLetter, error) {
	rows, err := r.q.ListDeadLetters(ctx, sqlcgen.ListDeadLettersParams{
		Limit: int64(limit), Offset: int64(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("list dead letters: %w", err)
	}
	var out []deadletter.DeadLetter
	for _, row := range rows {
		out = append(out, *toDeadLetter(row))
	}
	return out, nil
}

// Count is how many dead letters List pages over.
func (r *DeadLettersRepo) Count(ctx context.Context) (int, error) {
	n, err := r.q.CountDeadLetters(ctx)
	if err != nil {
		return 0, fmt.Errorf("count dead letters: %w", err)
	}
	return int(n), nil
}

func (r *DeadLettersRepo) Delete(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteDeadLetter(ctx, id)
		if err != nil {
			return fmt.Errorf("delete dead letter %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("delete dead letter %s: %w", id, apperrs.ErrNotFound)
		}
		return nil
	})
}

// Requeue replays a relayed dead letter through the outbox: one transaction deletes it and marks its outbox row
// unpublished again, so the relay delivers it as it did the first time. It reports false and changes nothing for an
// event that never went through the outbox, and refuses while the row is still being delivered.
func (r *DeadLettersRepo) Requeue(ctx context.Context, id string) (bool, error) {
	requeued := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.GetDeadLetter(ctx, id); err != nil {
			return fmt.Errorf("requeue dead letter %s: %w", id, notFoundIfNoRows(err))
		}
		published, err := q.OutboxPublished(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("requeue dead letter %s: %w", id, err)
		}
		if published == 0 {
			return fmt.Errorf("%w: event %s is still being delivered; replay it once that ends", apperrs.ErrConflict, id)
		}
		if _, err := q.RepublishOutbox(ctx, id); err != nil {
			return fmt.Errorf("requeue dead letter %s: %w", id, err)
		}
		if _, err := q.DeleteDeadLetter(ctx, id); err != nil {
			return fmt.Errorf("requeue dead letter %s: %w", id, err)
		}
		requeued = true
		return nil
	})
	return requeued, err
}

func toDeadLetter(row sqlcgen.DeadLetter) *deadletter.DeadLetter {
	return &deadletter.DeadLetter{
		ID:        row.ID,
		Topic:     row.Topic,
		Payload:   row.Payload,
		Error:     row.Error,
		Attempts:  int(row.Attempts),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}
