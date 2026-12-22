package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.FieldRepo = (*TicketsRepo)(nil)

func (r *TicketsRepo) CreateField(ctx context.Context, f *tickets.Field, evts ...eventbus.OutboxEvent) error {
	options, err := json.Marshal(f.Options)
	if err != nil {
		return fmt.Errorf("encode field options: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.CountTicketFields(ctx, f.ProjectID)
		if err != nil {
			return fmt.Errorf("count fields: %w", err)
		}
		if n >= tickets.MaxFields {
			return tickets.ErrFieldsFull
		}
		if err := q.CreateTicketField(ctx, sqlcgen.CreateTicketFieldParams{
			ID: f.ID, ProjectID: f.ProjectID, Name: f.Name, Kind: string(f.Kind), Options: string(options), Removed: boolToInt(f.Removed), CreatedAt: f.CreatedAt.Unix(),
		}); err != nil {
			return fieldNameTaken(err)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// fieldNameTaken reads a refused field write as its name being taken, the one rule a cleaned field can still break.
func fieldNameTaken(err error) error {
	if errors.Is(classifyWriteErr(err), apperrs.ErrConflict) {
		return tickets.ErrFieldName
	}
	return err
}

func (r *TicketsRepo) GetField(ctx context.Context, id string) (*tickets.Field, error) {
	row, err := r.q.GetTicketField(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get field %s: %w", id, notFoundIfNoRows(err))
	}
	return toField(row)
}

func (r *TicketsRepo) ListFields(ctx context.Context, projectID string) ([]*tickets.Field, error) {
	rows, err := r.q.ListTicketFields(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list fields: %w", err)
	}
	out := make([]*tickets.Field, len(rows))
	for i, row := range rows {
		if out[i], err = toField(row); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *TicketsRepo) UpdateField(ctx context.Context, id string, change tickets.FieldChange) (*tickets.Field, error) {
	var f *tickets.Field
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetTicketField(ctx, id)
		if err != nil {
			return fmt.Errorf("get field %s: %w", id, notFoundIfNoRows(err))
		}
		if f, err = toField(row); err != nil {
			return err
		}
		evts, err := change(f)
		if err != nil {
			return err
		}
		options, err := json.Marshal(f.Options)
		if err != nil {
			return fmt.Errorf("encode field options: %w", err)
		}
		if _, err := q.UpdateTicketField(ctx, sqlcgen.UpdateTicketFieldParams{Name: f.Name, Options: string(options), Removed: boolToInt(f.Removed), ID: id}); err != nil {
			return fieldNameTaken(err)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (r *TicketsRepo) ListFieldValues(ctx context.Context, ticketID string) ([]tickets.FieldValue, error) {
	rows, err := r.q.ListTicketFieldValues(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list field values: %w", err)
	}
	out := make([]tickets.FieldValue, len(rows))
	for i, row := range rows {
		out[i] = tickets.FieldValue{FieldID: row.ID, Name: row.Name, Kind: tickets.FieldKind(row.Kind), Value: row.Value}
	}
	return out, nil
}

func (r *TicketsRepo) SetFieldValue(ctx context.Context, ticketID, fieldID, value string, changes []tickets.Change, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := setFieldValue(ctx, q, ticketID, fieldID, value)
		if n == 0 && err == nil && value == "" {
			return nil
		}
		if err := affectedOne(n, classifyWriteErr(err), "field %s", fieldID); err != nil {
			return err
		}
		if err := q.BumpTicketRevision(ctx, ticketID); err != nil {
			return fmt.Errorf("count the change to ticket %s: %w", ticketID, err)
		}
		if err := writeTicketChanges(ctx, q, ticketID, changes); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func setFieldValue(ctx context.Context, q *sqlcgen.Queries, ticketID, fieldID, value string) (int64, error) {
	if value == "" {
		return q.DeleteTicketFieldValue(ctx, sqlcgen.DeleteTicketFieldValueParams{TicketID: ticketID, FieldID: fieldID})
	}
	return q.SetTicketFieldValue(ctx, sqlcgen.SetTicketFieldValueParams{Value: value, TicketID: ticketID, FieldID: fieldID})
}

func toField(row sqlcgen.TicketField) (*tickets.Field, error) {
	f := &tickets.Field{ID: row.ID, ProjectID: row.ProjectID, Name: row.Name, Kind: tickets.FieldKind(row.Kind), Removed: row.Removed != 0,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC()}
	if err := json.Unmarshal([]byte(row.Options), &f.Options); err != nil {
		return nil, fmt.Errorf("decode options of field %s: %w", row.ID, err)
	}
	return f, nil
}
