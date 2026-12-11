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

// underIntakeCap refuses a report past its form's caps, counted inside the write that would insert it.
func underIntakeCap(ctx context.Context, q *sqlcgen.Queries, projectID string, c *tickets.IntakeCap) error {
	if c == nil {
		return nil
	}
	row, err := q.IntakeFiledSince(ctx, sqlcgen.IntakeFiledSinceParams{ProjectID: sql.NullString{String: projectID, Valid: true}, CreatedAt: c.Since.Unix()})
	if err != nil {
		return fmt.Errorf("intake reports of project %s: %w", projectID, err)
	}
	if int(row.Reports) >= c.Reports || row.Bytes+c.Adding > c.Bytes {
		return tickets.ErrIntakeCap
	}
	return nil
}

func toIntakeForm(row sqlcgen.IntakeForm) *tickets.IntakeForm {
	return &tickets.IntakeForm{ProjectID: row.ProjectID, Site: row.Site, Title: row.Title, UpdatedBy: row.UpdatedBy,
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()}
}
