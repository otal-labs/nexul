package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.IntakeStore = (*TicketsRepo)(nil)

func (r *TicketsRepo) IntakeForm(ctx context.Context, projectID string) (*tickets.IntakeForm, error) {
	row, err := r.q.IntakeFormOfProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("intake form of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return toIntakeForm(row), nil
}

func (r *TicketsRepo) IntakeFormBySite(ctx context.Context, site string) (*tickets.IntakeForm, error) {
	row, err := r.q.IntakeFormBySite(ctx, site)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toIntakeForm(row), nil
}

func (r *TicketsRepo) SaveIntakeForm(ctx context.Context, f *tickets.IntakeForm, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertIntakeForm(ctx, sqlcgen.UpsertIntakeFormParams{
			ProjectID: f.ProjectID, Site: f.Site, Title: f.Title, UpdatedBy: f.UpdatedBy, UpdatedAt: f.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save intake form of project %s: %w", f.ProjectID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *TicketsRepo) IntakeFiledSince(ctx context.Context, projectID string, since time.Time) (int, int64, error) {
	row, err := r.q.IntakeFiledSince(ctx, sqlcgen.IntakeFiledSinceParams{ProjectID: sql.NullString{String: projectID, Valid: true}, CreatedAt: since.Unix()})
	if err != nil {
		return 0, 0, fmt.Errorf("intake reports of project %s: %w", projectID, err)
	}
	return int(row.Reports), row.Bytes, nil
}

func toIntakeForm(row sqlcgen.IntakeForm) *tickets.IntakeForm {
	return &tickets.IntakeForm{ProjectID: row.ProjectID, Site: row.Site, Title: row.Title, UpdatedBy: row.UpdatedBy,
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()}
}
