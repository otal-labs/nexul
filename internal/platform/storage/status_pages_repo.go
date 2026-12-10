package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.StatusPageRepo = (*StatusPagesRepo)(nil)

// StatusPagesRepo backs deploy.StatusPageRepo: a project's page, its listed stacks and its incidents' summaries, and
// the stretches a page reads across outages, error-rate episodes and checks.
type StatusPagesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StatusPagesRepo) StatusPage(ctx context.Context, projectID string) (*deploy.StatusPage, error) {
	row, err := r.q.GetStatusPage(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get status page of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	p := toStatusPage(row)
	if p.Stacks, err = r.StatusStacks(ctx, projectID); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *StatusPagesRepo) StatusPageBySite(ctx context.Context, site string) (*deploy.StatusPage, error) {
	row, err := r.q.GetStatusPageBySite(ctx, site)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toStatusPage(row), nil
}

func (r *StatusPagesRepo) SaveStatusPage(ctx context.Context, p *deploy.StatusPage, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.UpsertStatusPage(ctx, sqlcgen.UpsertStatusPageParams{
			ProjectID: p.ProjectID, Site: p.Site, Title: p.Title, UpdatedBy: p.UpdatedBy, UpdatedAt: p.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save status page of project %s: %w", p.ProjectID, classifyWriteErr(err))
		}
		if err := q.DeleteStatusPageStacks(ctx, p.ProjectID); err != nil {
			return fmt.Errorf("clear stacks of status page %s: %w", p.ProjectID, err)
		}
		for i, l := range p.Stacks {
			err := q.InsertStatusPageStack(ctx, sqlcgen.InsertStatusPageStackParams{ProjectID: p.ProjectID, StackID: l.StackID, Name: l.Name, Position: int64(i)})
			if err != nil {
				return fmt.Errorf("list stack %s on status page %s: %w", l.StackID, p.ProjectID, classifyWriteErr(err))
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StatusPagesRepo) SaveIncidentSummary(ctx context.Context, projectID, incidentID, summary, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.TouchStatusPage(ctx, sqlcgen.TouchStatusPageParams{UpdatedBy: by, UpdatedAt: at.Unix(), ProjectID: projectID})
		if err != nil {
			return fmt.Errorf("touch status page %s: %w", projectID, err)
		}
		if n == 0 {
			return fmt.Errorf("status page %s: %w", projectID, notFoundIfNoRows(sql.ErrNoRows))
		}
		err = q.DeleteStatusPageNote(ctx, sqlcgen.DeleteStatusPageNoteParams{ProjectID: projectID, IncidentID: incidentID})
		if summary != "" {
			err = q.UpsertStatusPageNote(ctx, sqlcgen.UpsertStatusPageNoteParams{ProjectID: projectID, IncidentID: incidentID, Summary: summary, UpdatedBy: by, UpdatedAt: at.Unix()})
		}
		if err != nil {
			return fmt.Errorf("save summary of incident %s: %w", incidentID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StatusPagesRepo) StatusStacks(ctx context.Context, projectID string) ([]deploy.StatusPageStack, error) {
	rows, err := r.q.ListStatusPageStacks(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list stacks of status page %s: %w", projectID, err)
	}
	out := make([]deploy.StatusPageStack, len(rows))
	for i, row := range rows {
		out[i] = deploy.StatusPageStack{StackID: row.StackID, Name: row.Name}
	}
	return out, nil
}

func (r *StatusPagesRepo) StatusStretches(ctx context.Context, projectID string, since time.Time, limit int) ([]deploy.StatusStretch, error) {
	rows, err := r.q.ListStatusStretches(ctx, sqlcgen.ListStatusStretchesParams{ProjectID: projectID, Since: sql.NullInt64{Int64: since.Unix(), Valid: true}, MaxRows: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list stretches of status page %s: %w", projectID, err)
	}
	out := make([]deploy.StatusStretch, len(rows))
	for i, row := range rows {
		out[i] = deploy.StatusStretch{Kind: row.Kind, ID: row.ID, StackID: row.StackID, StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt)}
	}
	return out, nil
}

func (r *StatusPagesRepo) IncidentSummaries(ctx context.Context, projectID string, incidentIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(incidentIDs) == 0 {
		return out, nil
	}
	list, err := json.Marshal(incidentIDs)
	if err != nil {
		return nil, fmt.Errorf("encode incident ids: %w", err)
	}
	rows, err := r.q.ListStatusPageNotes(ctx, sqlcgen.ListStatusPageNotesParams{ProjectID: projectID, IncidentIds: string(list)})
	if err != nil {
		return nil, fmt.Errorf("list summaries of status page %s: %w", projectID, err)
	}
	for _, row := range rows {
		out[row.IncidentID] = row.Summary
	}
	return out, nil
}

func toStatusPage(row sqlcgen.StatusPage) *deploy.StatusPage {
	return &deploy.StatusPage{
		ProjectID: row.ProjectID, Site: row.Site, Public: row.Site != "", Title: row.Title, Version: int(row.Version),
		UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(), Stacks: []deploy.StatusPageStack{},
	}
}
