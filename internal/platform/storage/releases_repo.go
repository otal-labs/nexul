package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.ReleaseRepo = (*TicketsRepo)(nil)

func (r *TicketsRepo) CreateRelease(ctx context.Context, rel *tickets.Release, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateRelease(ctx, sqlcgen.CreateReleaseParams{
			ID: rel.ID, ProjectID: rel.ProjectID, Name: rel.Name, ReleasedOn: rel.Date, State: string(rel.State), NotesDocID: rel.NotesDocID,
			Archived: boolToInt(rel.Archived), CreatedBy: rel.CreatedBy, CreatedAt: rel.CreatedAt.Unix(), UpdatedAt: rel.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert release %s: %w", rel.ID, classifyWriteErr(err))
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) GetRelease(ctx context.Context, id string) (*tickets.Release, error) {
	row, err := r.q.GetRelease(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get release %s: %w", id, notFoundIfNoRows(err))
	}
	return toRelease(row), nil
}

func (r *TicketsRepo) ReleaseOfNotes(ctx context.Context, docID string) (*tickets.Release, error) {
	row, err := r.q.GetReleaseByNotesDoc(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("get the release of doc %s: %w", docID, notFoundIfNoRows(err))
	}
	return toRelease(row), nil
}

func (r *TicketsRepo) DeleteRelease(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteRelease(ctx, id)
		if err != nil {
			return classifyWriteErr(err)
		}
		if n == 0 {
			return apperrs.ErrNotFound
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) PageReleases(ctx context.Context, projectID string, archived bool, w paging.Window) ([]*tickets.Release, int, error) {
	total, err := r.q.CountReleases(ctx, sqlcgen.CountReleasesParams{ProjectID: projectID, Archived: boolToInt(archived)})
	if err != nil {
		return nil, 0, fmt.Errorf("count releases: %w", err)
	}
	rows, err := r.q.PageReleases(ctx, sqlcgen.PageReleasesParams{ProjectID: projectID, Archived: boolToInt(archived), Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("page releases: %w", err)
	}
	out := make([]*tickets.Release, len(rows))
	for i, row := range rows {
		out[i] = toRelease(row)
	}
	return out, int(total), nil
}

func (r *TicketsRepo) UpdateRelease(ctx context.Context, id string, change tickets.ReleaseChange) (*tickets.Release, error) {
	var rel *tickets.Release
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetRelease(ctx, id)
		if err != nil {
			return fmt.Errorf("get release %s: %w", id, notFoundIfNoRows(err))
		}
		rel = toRelease(row)
		evts, err := change(rel)
		if err != nil || len(evts) == 0 {
			return err
		}
		if _, err := q.UpdateRelease(ctx, sqlcgen.UpdateReleaseParams{
			Name: rel.Name, ReleasedOn: rel.Date, State: string(rel.State), NotesDocID: rel.NotesDocID, Archived: boolToInt(rel.Archived),
			UpdatedAt: rel.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return classifyWriteErr(err)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return rel, nil
}

func (r *TicketsRepo) TicketRelease(ctx context.Context, ticketID string) (string, error) {
	id, err := r.q.GetTicketRelease(ctx, ticketID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("release of ticket %s: %w", ticketID, err)
	}
	return id, nil
}

func (r *TicketsRepo) SetTicketRelease(ctx context.Context, ticketID, releaseID string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.DeleteTicketRelease(ctx, ticketID)
		if releaseID != "" {
			err = q.SetTicketRelease(ctx, sqlcgen.SetTicketReleaseParams{TicketID: ticketID, ReleaseID: releaseID, AddedAt: at.Unix()})
		}
		if err != nil {
			return fmt.Errorf("set release of ticket %s: %w", ticketID, classifyWriteErr(err))
		}
		if err := settle(ctx, q, ticketID, settledRelease); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) ShareWorkspace(ctx context.Context, projectA, projectB string) (bool, error) {
	same, err := r.q.ReleaseProjectsShareWorkspace(ctx, sqlcgen.ReleaseProjectsShareWorkspaceParams{A: projectA, B: projectB})
	if err != nil {
		return false, fmt.Errorf("compare workspaces of projects %s and %s: %w", projectA, projectB, err)
	}
	return same, nil
}

// SearchReleases reads the newest live releases of a workspace whose name holds needle, for the search box to filter by
// access.
func (r *TicketsRepo) SearchReleases(ctx context.Context, workspaceID, needle string, limit int) ([]*tickets.Release, error) {
	rows, err := r.q.SearchReleasesInWorkspace(ctx, sqlcgen.SearchReleasesInWorkspaceParams{WorkspaceID: workspaceID, Needle: strings.ToLower(needle), RowLimit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("search releases in workspace %s: %w", workspaceID, err)
	}
	out := make([]*tickets.Release, len(rows))
	for i, row := range rows {
		out[i] = toRelease(row)
	}
	return out, nil
}

func toRelease(row sqlcgen.Release) *tickets.Release {
	return &tickets.Release{
		ID: row.ID, ProjectID: row.ProjectID, Name: row.Name, Date: row.ReleasedOn, State: tickets.ReleaseState(row.State),
		NotesDocID: row.NotesDocID, Archived: row.Archived != 0, CreatedBy: row.CreatedBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}
