package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

type OutboxRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Unpublished satisfies outbox.Storer directly; the entry shape is owned by outbox, this repo just persists it.
func (r *OutboxRepo) Unpublished(ctx context.Context, limit int, except ...string) ([]outbox.Entry, error) {
	rows, err := r.q.ListUnpublishedOutbox(ctx, sqlcgen.ListUnpublishedOutboxParams{Except: idsJSON(except), Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list pending outbox: %w", err)
	}
	var out []outbox.Entry
	for _, row := range rows {
		out = append(out, outbox.Entry{
			ID: row.ID, Topic: row.Topic, Payload: row.Payload,
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), HeldTo: splitHeldTo(row.HeldTo), Narrowed: row.Narrowed != 0,
		})
	}
	return out, nil
}

// Event is the event stored as id with the people it names as its readers, or false once retention deleted it.
func (r *OutboxRepo) Event(ctx context.Context, id string) (eventbus.Event, bool, error) {
	row, err := r.q.GetOutboxEvent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return eventbus.Event{}, false, nil
	}
	if err != nil {
		return eventbus.Event{}, false, fmt.Errorf("get event %s: %w", id, err)
	}
	payload, audience := eventbus.SplitAudience(row.Payload)
	return eventbus.Event{ID: id, Topic: row.Topic, Payload: payload, Audience: audience}, true, nil
}

func (r *OutboxRepo) MarkPublished(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkOutboxPublished(ctx, id)
		return affectedOne(n, err, "mark outbox %s published", id)
	})
}

// Record writes ev to the outbox once per receipt, kept in processed_events in the same transaction; no receipt always writes.
func (r *OutboxRepo) Record(ctx context.Context, receipt string, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if receipt != "" {
			n, err := r.q.WithTx(tx).ClaimProcessedEvent(ctx, sqlcgen.ClaimProcessedEventParams{EventID: receipt, ProcessedAt: time.Now().UTC().Unix()})
			if err != nil {
				return fmt.Errorf("claim receipt %s: %w", receipt, err)
			}
			if n == 0 {
				return nil
			}
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

// insertOutboxRow is the shared enqueue every repo's write transaction uses: same tx as the row it announces.
func insertOutboxRow(ctx context.Context, tx *sql.Tx, id, topic string, payload any) error {
	b, err := jsonx.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}
	held := strings.Join(eventbus.HeldTo(ctx), ",")
	if err := sqlcgen.New(tx).EnqueueOutbox(ctx, sqlcgen.EnqueueOutboxParams{ID: id, Topic: topic, Payload: b, HeldTo: held, Narrowed: boolToInt(eventbus.Narrowed(ctx))}); err != nil {
		return fmt.Errorf("enqueue outbox %s: %w", id, classifyWriteErr(err))
	}
	return nil
}

// splitHeldTo reads the comma-joined ask-first tools an outbox row was written under; tool names hold no commas.
func splitHeldTo(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}
