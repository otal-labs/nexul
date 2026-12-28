package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ integrations.SchemaStore = (*EventSchemasRepo)(nil)
var _ integrations.AuditStore = (*AuditRepo)(nil)

// EventSchemasRepo persists the event-schema catalog; Publish leaves an existing topic/version untouched.
type EventSchemasRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *EventSchemasRepo) Publish(ctx context.Context, entries ...integrations.SchemaEntry) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, entry := range entries {
			err := q.PublishSchema(ctx, sqlcgen.PublishSchemaParams{
				Topic: entry.Topic, Version: int64(entry.Version), Schema: entry.Schema, CreatedAt: entry.CreatedAt.Unix(),
			})
			if err != nil {
				return fmt.Errorf("publish schema %s v%d: %w", entry.Topic, entry.Version, err)
			}
		}
		return nil
	})
}

func (r *EventSchemasRepo) Catalog(ctx context.Context) ([]integrations.SchemaEntry, error) {
	rows, err := r.q.ListSchemaCatalog(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schema catalog: %w", err)
	}
	var out []integrations.SchemaEntry
	for _, row := range rows {
		out = append(out, toSchemaEntry(row))
	}
	return out, nil
}

func toSchemaEntry(row sqlcgen.EventSchema) integrations.SchemaEntry {
	return integrations.SchemaEntry{
		Topic:     row.Topic,
		Version:   int(row.Version),
		Schema:    row.Schema,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}

// AuditRepo persists audit-log rows.
type AuditRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	stream *auditStream
}

// Append writes the row, and queues it for the audit stream while the stream is on and unlocked; a computer's
// activity is never in the audit log, so it is never streamed.
func (r *AuditRepo) Append(ctx context.Context, entry integrations.AuditEntry) error {
	stream := entry.ComputerID == "" && r.stream.queues(ctx)
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := appendAudit(ctx, r.q.WithTx(tx), sqlcgen.AppendAuditParams{
			ID:         entry.ID,
			ActorType:  entry.ActorType,
			ActorID:    entry.ActorID,
			TokenID:    sql.NullString{String: entry.TokenID, Valid: entry.TokenID != ""},
			Action:     entry.Action,
			CreatedAt:  entry.CreatedAt.Unix(),
			ComputerID: entry.ComputerID, ComputerOwnerID: entry.ComputerOwnerID, JobID: entry.JobID,
			Via: nullStringOrNil(entry.Via), ViaComputerID: nullStringOrNil(entry.ViaComputerID), ViaTrailID: nullStringOrNil(entry.ViaTrailID),
		}, stream)
		if err != nil {
			return fmt.Errorf("append audit: %w", err)
		}
		return nil
	})
}

func (r *AuditRepo) List(ctx context.Context, limit int) ([]integrations.AuditEntry, error) {
	rows, err := r.q.ListAudit(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	var out []integrations.AuditEntry
	for _, row := range rows {
		out = append(out, toAuditEntry(row))
	}
	return out, nil
}

func (r *AuditRepo) ListComputerActivity(ctx context.Context, limit int) ([]integrations.ComputerActivity, error) {
	rows, err := r.q.ListComputerActivity(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list computer activity: %w", err)
	}
	out := make([]integrations.ComputerActivity, 0, len(rows))
	for _, row := range rows {
		a := integrations.ComputerActivity{
			ID: row.AuditLog.ID, ActorType: row.AuditLog.ActorType, ActorID: row.AuditLog.ActorID, Action: row.AuditLog.Action,
			CreatedAt: time.Unix(row.AuditLog.CreatedAt, 0).UTC(), ComputerID: row.AuditLog.ComputerID, ComputerName: row.ComputerName,
			OwnerID: row.AuditLog.ComputerOwnerID, OwnerName: row.OwnerName, JobID: row.AuditLog.JobID, Command: row.Command,
			JobStatus: row.JobStatus, Output: row.Output,
		}
		if row.ExitCode.Valid {
			code := int(row.ExitCode.Int64)
			a.ExitCode = &code
		}
		out = append(out, a)
	}
	return out, nil
}

func toAuditEntry(row sqlcgen.AuditLog) integrations.AuditEntry {
	entry := integrations.AuditEntry{
		ID:        row.ID,
		ActorType: row.ActorType,
		ActorID:   row.ActorID,
		Action:    row.Action,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
	if row.TokenID.Valid {
		entry.TokenID = row.TokenID.String
	}
	entry.Via, entry.ViaComputerID, entry.ViaTrailID = row.Via.String, row.ViaComputerID.String, row.ViaTrailID.String
	return entry
}

// DeleteBefore deletes at most limit unchained rows and limit chained rows created before before, in one serialized
// write.
func (r *AuditRepo) DeleteBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		loose, err := q.DeleteAuditBefore(ctx, sqlcgen.DeleteAuditBeforeParams{Before: before.Unix(), MaxRows: int64(limit)})
		if err != nil {
			return fmt.Errorf("delete audit rows before %s: %w", before, err)
		}
		chained, err := pruneAuditChain(ctx, q, before, limit)
		n = loose + chained
		return err
	})
	return n, err
}
