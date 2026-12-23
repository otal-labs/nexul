package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ integrations.EventRetentionStore = (*EventRetentionRepo)(nil)

// EventRetentionRepo deletes the dedupe records, published outbox rows, finished integration deliveries, deploy log lines, error groups and trashed docs past their retention.
type EventRetentionRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// DeleteProcessedBefore deletes at most limit dedupe records processed before before, in one serialized write.
func (r *EventRetentionRepo) DeleteProcessedBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	return r.delete(ctx, "processed events", before, func(q *sqlcgen.Queries) (int64, error) {
		return q.DeleteProcessedEventsBefore(ctx, sqlcgen.DeleteProcessedEventsBeforeParams{Before: before.Unix(), MaxRows: int64(limit)})
	})
}

// DeleteOutboxBefore deletes at most limit published rows older than before that no enabled automation still has to read
// and no dead letter since replayable needs.
func (r *EventRetentionRepo) DeleteOutboxBefore(ctx context.Context, before, replayable time.Time, limit int) (int64, error) {
	return r.delete(ctx, "outbox rows", before, func(q *sqlcgen.Queries) (int64, error) {
		return q.DeleteOutboxBefore(ctx, sqlcgen.DeleteOutboxBeforeParams{Before: before.Unix(), Replayable: replayable.Unix(), MaxRows: int64(limit)})
	})
}

// DeleteDeliveriesBefore deletes at most limit finished integration deliveries made before before, in one serialized write.
func (r *EventRetentionRepo) DeleteDeliveriesBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	return r.delete(ctx, "integration deliveries", before, func(q *sqlcgen.Queries) (int64, error) {
		return q.DeleteIntegrationDeliveriesBefore(ctx, sqlcgen.DeleteIntegrationDeliveriesBeforeParams{Before: before.Unix(), MaxRows: int64(limit)})
	})
}

// DeleteDeployLogBefore deletes at most limit deploy log lines (stamped in milliseconds) before before, in one serialized write.
func (r *EventRetentionRepo) DeleteDeployLogBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	return r.delete(ctx, "deploy log lines", before, func(q *sqlcgen.Queries) (int64, error) {
		return q.DeleteDeployLogLinesBefore(ctx, sqlcgen.DeleteDeployLogLinesBeforeParams{Before: before.UnixMilli(), MaxRows: int64(limit)})
	})
}

// DeleteErrorGroupsBefore deletes at most limit error groups last seen before before, in one serialized write.
func (r *EventRetentionRepo) DeleteErrorGroupsBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	return r.delete(ctx, "error groups", before, func(q *sqlcgen.Queries) (int64, error) {
		return q.DeleteErrorGroupsBefore(ctx, sqlcgen.DeleteErrorGroupsBeforeParams{Before: before.Unix(), MaxRows: int64(limit)})
	})
}

// DeleteTrashedDocsBefore deletes for good at most limit docs moved to the trash before before, each with its doc.deleted
// event, in one serialized write.
func (r *EventRetentionRepo) DeleteTrashedDocsBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListTrashedDocsBefore(ctx, sqlcgen.ListTrashedDocsBeforeParams{Before: sql.NullInt64{Int64: before.Unix(), Valid: true}, MaxRows: int64(limit)})
		if err != nil {
			return fmt.Errorf("list docs trashed before %s: %w", before, err)
		}
		for _, row := range rows {
			evt := eventbus.OutboxEvent{ID: ids.New(), Topic: docs.TopicDeleted, Payload: docs.DeletedEvent{ID: row.ID, Title: row.Title, ProjectID: row.ProjectID}}
			if err := purgeDoc(ctx, tx, q, row.ID, []eventbus.OutboxEvent{evt}); err != nil {
				return err
			}
		}
		n = int64(len(rows))
		return nil
	})
	return n, err
}

func (r *EventRetentionRepo) delete(ctx context.Context, what string, before time.Time, run func(*sqlcgen.Queries) (int64, error)) (int64, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var err error
		n, err = run(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("delete %s before %s: %w", what, before, err)
		}
		return nil
	})
	return n, err
}
