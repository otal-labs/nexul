package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.DegradedRepo = (*DegradedRepo)(nil)

// DegradedRepo backs deploy.DegradedRepo: the degraded_episodes table.
type DegradedRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *DegradedRepo) Open(ctx context.Context, d *deploy.Degraded, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateDegradedEpisode(ctx, sqlcgen.CreateDegradedEpisodeParams{
			ID: d.ID, StackID: d.StackID, Service: d.Service, Container: d.Container, StartedAt: d.StartedAt.Unix(), Output: d.Output,
		})
		if err != nil {
			return fmt.Errorf("insert degraded episode %s: %w", d.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DegradedRepo) SetOutput(ctx context.Context, id, output string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetDegradedEpisodeOutput(ctx, sqlcgen.SetDegradedEpisodeOutputParams{Output: output, ID: id}); err != nil {
			return fmt.Errorf("set output of degraded episode %s: %w", id, err)
		}
		return nil
	})
}

func (r *DegradedRepo) Close(ctx context.Context, id string, endedAt time.Time, by string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).CloseDegradedEpisode(ctx, sqlcgen.CloseDegradedEpisodeParams{EndedAt: sql.NullInt64{Int64: endedAt.Unix(), Valid: true}, EndedBy: by, ID: id})
		if err := affectedOne(n, err, "close degraded episode %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DegradedRepo) ListOpenByStack(ctx context.Context, stackID string) ([]*deploy.Degraded, error) {
	rows, err := r.q.ListOpenDegradedByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list degraded episodes of stack %s: %w", stackID, err)
	}
	return toDegradedList(rows), nil
}

func (r *DegradedRepo) ListOpenByMachine(ctx context.Context, machine string) ([]*deploy.Degraded, error) {
	rows, err := r.q.ListOpenDegradedByMachine(ctx, machine)
	if err != nil {
		return nil, fmt.Errorf("list degraded episodes on machine %s: %w", machine, err)
	}
	return toDegradedList(rows), nil
}

func toDegradedList(rows []sqlcgen.DegradedEpisode) []*deploy.Degraded {
	out := make([]*deploy.Degraded, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDegraded(row))
	}
	return out
}

func toDegraded(row sqlcgen.DegradedEpisode) *deploy.Degraded {
	d := &deploy.Degraded{
		ID: row.ID, StackID: row.StackID, Service: row.Service, Container: row.Container,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), Output: row.Output, EndedBy: row.EndedBy,
	}
	if row.EndedAt.Valid {
		end := time.Unix(row.EndedAt.Int64, 0).UTC()
		d.EndedAt = &end
	}
	return d
}
