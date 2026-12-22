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

var _ tickets.VisualRepo = (*TicketsRepo)(nil)

func (r *TicketsRepo) ListVisualPages(ctx context.Context, projectID string) ([]string, error) {
	paths, err := r.q.ListVisualPages(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list visual pages: %w", err)
	}
	return paths, nil
}

func (r *TicketsRepo) SaveVisualPages(ctx context.Context, projectID string, paths []string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.RemoveVisualPages(ctx, sqlcgen.RemoveVisualPagesParams{RemovedAt: at.Unix(), ProjectID: projectID}); err != nil {
			return fmt.Errorf("clear visual pages: %w", err)
		}
		for i, path := range paths {
			if err := q.SaveVisualPage(ctx, sqlcgen.SaveVisualPageParams{ProjectID: projectID, Path: path, Position: int64(i), CreatedAt: at.Unix()}); err != nil {
				return fmt.Errorf("save visual page: %w", classifyWriteErr(err))
			}
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) ListVisualShots(ctx context.Context, ticketID string) ([]tickets.VisualShot, error) {
	rows, err := r.q.ListVisualShots(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list pictures of ticket %s: %w", ticketID, err)
	}
	out := make([]tickets.VisualShot, len(rows))
	for i, row := range rows {
		v := row.VisualShot
		out[i] = tickets.VisualShot{
			TicketID: v.TicketID, ProjectID: v.ProjectID, Path: v.Path, Width: int(v.Width),
			Picture:    tickets.NewVisualImage(v.PictureID, int(row.PictureWidth), int(row.PictureHeight)),
			ComparedTo: v.ComparedTo, ChangedPixels: int(v.ChangedPixels), DeployID: v.DeployID, Commit: v.DeployCommit,
			Author: v.Author, ByAgent: v.ByAgent != 0, CreatedAt: time.Unix(v.CreatedAt, 0).UTC(),
		}
	}
	return out, nil
}

func (r *TicketsRepo) ListVisualBaselines(ctx context.Context, projectID string) ([]tickets.VisualBaseline, error) {
	rows, err := r.q.ListVisualBaselines(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list baselines of project %s: %w", projectID, err)
	}
	out := make([]tickets.VisualBaseline, len(rows))
	for i, row := range rows {
		out[i] = toVisualBaseline(row.VisualBaseline)
		out[i].Picture = tickets.NewVisualImage(row.VisualBaseline.PictureID, int(row.PictureWidth), int(row.PictureHeight))
		out[i].TicketID, out[i].TicketMerged = row.Ticket.String, row.FinishedAt.Valid
		if row.Ticket.Valid && row.Prefix != "" {
			out[i].TicketKey = fmt.Sprintf("%s-%d", row.Prefix, row.Number.Int64)
		}
	}
	return out, nil
}

func (r *TicketsRepo) GetVisualPicture(ctx context.Context, id string) (*tickets.VisualFile, error) {
	row, err := r.q.GetVisualPicture(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get picture %s: %w", id, notFoundIfNoRows(err))
	}
	return &tickets.VisualFile{ID: row.ID, ProjectID: row.ProjectID, Pixels: row.Pixels, Width: int(row.Width), Height: int(row.Height), Data: row.Data}, nil
}

func (r *TicketsRepo) SaveVisualShot(ctx context.Context, shot tickets.VisualShot, file tickets.VisualFile, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		listed, err := q.VisualPageListed(ctx, sqlcgen.VisualPageListedParams{ProjectID: shot.ProjectID, Path: shot.Path})
		if err != nil {
			return fmt.Errorf("look up visual page: %w", err)
		}
		if listed == 0 {
			return tickets.ErrVisualPage
		}
		id, err := q.SaveVisualPicture(ctx, sqlcgen.SaveVisualPictureParams{
			ID: file.ID, ProjectID: file.ProjectID, Pixels: file.Pixels, Width: int64(file.Width), Height: int64(file.Height),
			Size: int64(len(file.Data)), Data: file.Data, CreatedAt: shot.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save picture: %w", classifyWriteErr(err))
		}
		if err := q.SaveVisualShot(ctx, sqlcgen.SaveVisualShotParams{
			TicketID: shot.TicketID, ProjectID: shot.ProjectID, Path: shot.Path, Width: int64(shot.Width), PictureID: id,
			ComparedTo: shot.ComparedTo, ChangedPixels: int64(shot.ChangedPixels), DeployID: shot.DeployID, DeployCommit: shot.Commit,
			Author: shot.Author, ByAgent: boolToInt(shot.ByAgent), CreatedAt: shot.CreatedAt.Unix(),
		}); err != nil {
			return fmt.Errorf("save picture on ticket: %w", classifyWriteErr(err))
		}
		if err := trimVisuals(ctx, q, shot.ProjectID, id); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// trimVisuals drops the pictures nothing shows, then, while the project holds more than MaxVisualBytes, its tickets' oldest
// and after them its oldest spare baselines. keep is the picture just handed over.
func trimVisuals(ctx context.Context, q *sqlcgen.Queries, projectID, keep string) error {
	for {
		if err := q.DeleteUnusedVisualPictures(ctx); err != nil {
			return fmt.Errorf("drop unused pictures: %w", err)
		}
		held, err := q.VisualBytes(ctx, projectID)
		if err != nil {
			return fmt.Errorf("weigh pictures: %w", err)
		}
		if held <= tickets.MaxVisualBytes {
			return nil
		}
		n, err := q.DeleteOldestVisualShot(ctx, sqlcgen.DeleteOldestVisualShotParams{ProjectID: projectID, Keep: keep})
		if err == nil && n == 0 {
			n, err = q.DeleteOldestSpareVisualBaseline(ctx, projectID)
		}
		if err != nil {
			return fmt.Errorf("drop oldest picture: %w", err)
		}
		if n == 0 {
			return nil
		}
	}
}

func (r *TicketsRepo) ApproveVisual(ctx context.Context, b tickets.VisualBaseline, over string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		shown, err := q.VisualShotPicture(ctx, sqlcgen.VisualShotPictureParams{TicketID: b.TicketID, ProjectID: b.ProjectID, Path: b.Path, Width: int64(b.Width)})
		if err != nil {
			return fmt.Errorf("picture on ticket %s: %w", b.TicketID, notFoundIfNoRows(err))
		}
		id, picture, err := currentVisualBaseline(ctx, q, b)
		if err != nil {
			return err
		}
		if shown != b.Picture.ID || id != over {
			return tickets.ErrVisualMoved
		}
		if picture == shown {
			return nil
		}
		if err := q.CreateVisualBaseline(ctx, sqlcgen.CreateVisualBaselineParams{
			ID: b.ID, ProjectID: b.ProjectID, Path: b.Path, Width: int64(b.Width), PictureID: b.Picture.ID, TicketID: b.TicketID,
			ApprovedBy: b.ApprovedBy, CreatedAt: b.ApprovedAt.Unix(),
		}); err != nil {
			return fmt.Errorf("create baseline: %w", classifyWriteErr(err))
		}
		if err := q.TrimVisualBaselines(ctx, sqlcgen.TrimVisualBaselinesParams{ProjectID: b.ProjectID, Path: b.Path, Width: int64(b.Width), Keep: tickets.KeptVisualBaselines}); err != nil {
			return fmt.Errorf("trim baselines: %w", err)
		}
		if err := q.DeleteUnusedVisualPictures(ctx); err != nil {
			return fmt.Errorf("drop unused pictures: %w", err)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// currentVisualBaseline is the id and picture of the baseline of b's page and width, both empty before the first.
func currentVisualBaseline(ctx context.Context, q *sqlcgen.Queries, b tickets.VisualBaseline) (id, picture string, err error) {
	rows, err := q.CurrentVisualBaseline(ctx, sqlcgen.CurrentVisualBaselineParams{ProjectID: b.ProjectID, Path: b.Path, Width: int64(b.Width)})
	if err != nil {
		return "", "", fmt.Errorf("current baseline: %w", err)
	}
	if len(rows) == 0 {
		return "", "", nil
	}
	return rows[0].ID, rows[0].PictureID, nil
}

func (r *TicketsRepo) GetVisualBaseline(ctx context.Context, id string) (*tickets.VisualBaseline, error) {
	row, err := r.q.GetVisualBaseline(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get baseline %s: %w", id, notFoundIfNoRows(err))
	}
	b := toVisualBaseline(row)
	return &b, nil
}

func (r *TicketsRepo) DropVisualBaseline(ctx context.Context, b tickets.VisualBaseline, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		current, _, err := currentVisualBaseline(ctx, q, b)
		if err != nil {
			return err
		}
		if current != b.ID {
			return tickets.ErrVisualMoved
		}
		n, err := q.DeleteVisualBaseline(ctx, b.ID)
		if err := affectedOne(n, err, "delete baseline %s", b.ID); err != nil {
			return err
		}
		if err := q.DeleteUnusedVisualPictures(ctx); err != nil {
			return fmt.Errorf("drop unused pictures: %w", err)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) SweepVisuals(ctx context.Context, before time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.DeleteOldVisualShots(ctx, before.Unix()); err != nil {
			return fmt.Errorf("drop old pictures on tickets: %w", err)
		}
		if err := q.DeleteOldVisualPages(ctx, before.Unix()); err != nil {
			return fmt.Errorf("drop old visual pages: %w", err)
		}
		if err := q.DeleteUnusedVisualPictures(ctx); err != nil {
			return fmt.Errorf("drop unused pictures: %w", err)
		}
		return nil
	})
}

func toVisualBaseline(row sqlcgen.VisualBaseline) tickets.VisualBaseline {
	return tickets.VisualBaseline{
		ID: row.ID, ProjectID: row.ProjectID, Path: row.Path, Width: int(row.Width), Picture: tickets.VisualImage{ID: row.PictureID},
		TicketID: row.TicketID, ApprovedBy: row.ApprovedBy, ApprovedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}
