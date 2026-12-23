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

var _ deploy.OnCallRepo = (*OnCallRepo)(nil)

// OnCallRepo backs deploy.OnCallRepo: projects' rotations, and the pages counted on service_outages.
type OnCallRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *OnCallRepo) Rotation(ctx context.Context, projectID string) (deploy.Rotation, error) {
	row, err := r.q.GetOnCallRotation(ctx, projectID)
	if err != nil {
		return deploy.Rotation{}, fmt.Errorf("get the rotation of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return deploy.Rotation{ProjectID: row.ProjectID, RoleID: row.RoleID, SetBy: row.SetBy}, nil
}

func (r *OnCallRepo) Rotations(ctx context.Context, workspaceID string) ([]deploy.Rotation, error) {
	rows, err := r.q.ListOnCallRotations(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the rotations of workspace %s: %w", workspaceID, err)
	}
	out := make([]deploy.Rotation, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.Rotation{ProjectID: row.ProjectID, RoleID: row.RoleID, SetBy: row.SetBy})
	}
	return out, nil
}

func (r *OnCallRepo) WatchedRotations(ctx context.Context, workspaceID string) ([]deploy.WatchedRotation, error) {
	rows, err := r.q.ListWatchedRotations(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the rotations to watch: %w", err)
	}
	out := make([]deploy.WatchedRotation, 0, len(rows))
	for _, row := range rows {
		rot := deploy.Rotation{ProjectID: row.OnCallRotation.ProjectID, RoleID: row.OnCallRotation.RoleID, SetBy: row.OnCallRotation.SetBy}
		out = append(out, deploy.WatchedRotation{Rotation: rot, WorkspaceID: row.WorkspaceID, EmptyTold: row.OnCallRotation.EmptyToldAt > 0})
	}
	return out, nil
}

func (r *OnCallRepo) MarkEmpty(ctx context.Context, rot deploy.Rotation, at time.Time, evts ...eventbus.OutboxEvent) error {
	told := int64(0)
	if !at.IsZero() {
		told = at.Unix()
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkRotationEmpty(ctx, sqlcgen.MarkRotationEmptyParams{At: told, ProjectID: rot.ProjectID, RoleID: rot.RoleID})
		if err != nil {
			return fmt.Errorf("mark the rotation of project %s: %w", rot.ProjectID, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *OnCallRepo) SetRotation(ctx context.Context, rot deploy.Rotation, by string, at time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteOnCallHandovers(ctx, rot.ProjectID); err != nil {
			return fmt.Errorf("drop the weeks handed over on project %s: %w", rot.ProjectID, err)
		}
		if rot.RoleID == "" {
			if err := q.DeleteOnCallRotation(ctx, rot.ProjectID); err != nil {
				return err
			}
			return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
		}
		err := q.SetOnCallRotation(ctx, sqlcgen.SetOnCallRotationParams{ProjectID: rot.ProjectID, RoleID: rot.RoleID, SetBy: by, Since: at.Unix()})
		if err != nil {
			return classifyWriteErr(err)
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}

func (r *OnCallRepo) Handovers(ctx context.Context, projectIDs []string, from time.Time) ([]deploy.Handover, error) {
	rows, err := r.q.ListOnCallHandovers(ctx, sqlcgen.ListOnCallHandoversParams{ProjectIds: idsJSON(projectIDs), FromWeek: from.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list the on-call weeks handed over: %w", err)
	}
	out := make([]deploy.Handover, 0, len(rows))
	for _, row := range rows {
		h := toHandover(row.OnCallHandover)
		h.Holder, h.For, h.From, h.To = row.Holder, row.Giver, row.Asker, row.Asked
		out = append(out, h)
	}
	return out, nil
}

func toHandover(row sqlcgen.OnCallHandover) deploy.Handover {
	h := deploy.Handover{ProjectID: row.ProjectID, Week: time.Unix(row.Week, 0).UTC(), HolderID: row.HolderID, ForID: row.ForID, FromID: row.OfferedBy, ToID: row.OfferedTo}
	if row.OfferEndsAt > 0 {
		h.OfferEnds = time.Unix(row.OfferEndsAt, 0).UTC()
	}
	return h
}

// handoverWrite runs one write on a week and its events, which go only when it found the week as it was read.
func (r *OnCallRepo) handoverWrite(ctx context.Context, h deploy.Handover, evts []eventbus.OutboxEvent, write func(*sqlcgen.Queries) (int64, error)) (bool, error) {
	done := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := write(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("write the on-call week %s of project %s: %w", h.Week.Format(time.DateOnly), h.ProjectID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		done = true
		return insertOutboxRows(ctx, tx, evts)
	})
	return done && err == nil, err
}

func (r *OnCallRepo) Offer(ctx context.Context, rot deploy.Rotation, h deploy.Handover, evt eventbus.OutboxEvent) (bool, error) {
	return r.handoverWrite(ctx, h, []eventbus.OutboxEvent{evt}, func(q *sqlcgen.Queries) (int64, error) {
		return q.OfferOnCallWeek(ctx, sqlcgen.OfferOnCallWeekParams{
			ProjectID: h.ProjectID, RoleID: rot.RoleID, Week: h.Week.Unix(), HolderID: h.HolderID, OfferedBy: h.FromID, OfferedTo: h.ToID, OfferEndsAt: h.OfferEnds.Unix(),
		})
	})
}

func (r *OnCallRepo) Take(ctx context.Context, h deploy.Handover, at time.Time, evt eventbus.OutboxEvent) (bool, error) {
	return r.handoverWrite(ctx, h, []eventbus.OutboxEvent{evt}, func(q *sqlcgen.Queries) (int64, error) {
		return q.TakeOnCallWeek(ctx, sqlcgen.TakeOnCallWeekParams{ProjectID: h.ProjectID, Week: h.Week.Unix(), OfferedBy: h.FromID, OfferedTo: h.ToID, At: at.Unix()})
	})
}

func (r *OnCallRepo) EndOffer(ctx context.Context, h deploy.Handover, evts ...eventbus.OutboxEvent) (bool, error) {
	return r.handoverWrite(ctx, h, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.ClearOnCallOffer(ctx, sqlcgen.ClearOnCallOfferParams{ProjectID: h.ProjectID, Week: h.Week.Unix(), OfferedBy: h.FromID, OfferedTo: h.ToID})
	})
}

func (r *OnCallRepo) Return(ctx context.Context, h deploy.Handover, evts ...eventbus.OutboxEvent) (bool, error) {
	return r.handoverWrite(ctx, h, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.ClearOnCallHolder(ctx, sqlcgen.ClearOnCallHolderParams{ProjectID: h.ProjectID, Week: h.Week.Unix(), HolderID: h.HolderID})
	})
}

func (r *OnCallRepo) EndedOffers(ctx context.Context, at time.Time) ([]deploy.Handover, error) {
	rows, err := r.q.ListEndedOnCallOffers(ctx, at.Unix())
	if err != nil {
		return nil, fmt.Errorf("list the on-call requests nobody answered: %w", err)
	}
	out := make([]deploy.Handover, 0, len(rows))
	for _, row := range rows {
		out = append(out, toHandover(row))
	}
	return out, nil
}

func (r *OnCallRepo) NextOfferEnd(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.NextOnCallOfferEnd(ctx)
	return nextAt(v, err, "next on-call request to end")
}

func (r *OnCallRepo) DropSpent(ctx context.Context, thisWeek time.Time) error {
	spent, err := r.q.CountSpentOnCallHandovers(ctx, thisWeek.Unix())
	if err != nil || spent == 0 {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).DeleteSpentOnCallHandovers(ctx, thisWeek.Unix())
	})
}

func (r *OnCallRepo) Pageable(ctx context.Context, limit int, recent time.Time) ([]deploy.PageableOutage, error) {
	rows, err := r.q.ListPageableOutages(ctx, sqlcgen.ListPageableOutagesParams{MaxPages: int64(limit), Recent: sql.NullInt64{Int64: recent.Unix(), Valid: true}})
	if err != nil {
		return nil, fmt.Errorf("list the outages to page for: %w", err)
	}
	out := make([]deploy.PageableOutage, 0, len(rows))
	for _, row := range rows {
		o := deploy.PageableOutage{Outage: *toOutage(row.ServiceOutage), StackName: row.StackName, ProjectID: row.ProjectID, WorkspaceID: row.WorkspaceID, RoleID: row.RoleID}
		if row.AckedAt > 0 {
			o.AckedAt = time.Unix(row.AckedAt, 0).UTC()
		}
		if row.StackPagedAt > 0 {
			o.StackPagedAt = time.Unix(row.StackPagedAt, 0).UTC()
		}
		out = append(out, o)
	}
	return out, nil
}

func (r *OnCallRepo) MarkPaged(ctx context.Context, outages []deploy.PageableOutage, userID string, at, recent time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		marked := int64(0)
		for _, o := range outages {
			n, err := r.q.WithTx(tx).MarkOutagePaged(ctx, sqlcgen.MarkOutagePagedParams{At: at.Unix(), UserID: userID, ID: o.ID, Recent: recent.Unix()})
			if err != nil {
				return fmt.Errorf("mark outage %s paged: %w", o.ID, err)
			}
			marked += n
		}
		if marked == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}

func (r *OnCallRepo) StretchStart(ctx context.Context, stackID string, from time.Time) (time.Time, error) {
	began, err := r.q.StartOfPagedStretch(ctx, sqlcgen.StartOfPagedStretchParams{StartedAt: from.Unix(), StackID: stackID})
	if err != nil {
		return time.Time{}, fmt.Errorf("read since when stack %s has been paging: %w", stackID, err)
	}
	return time.Unix(began, 0).UTC(), nil
}

func (r *OnCallRepo) Announce(ctx context.Context, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}
