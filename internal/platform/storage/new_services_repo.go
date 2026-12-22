package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/newservice"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ newservice.Repo = (*NewServicesRepo)(nil)

// NewServicesRepo stores the services being started from template repositories.
type NewServicesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *NewServicesRepo) Create(ctx context.Context, n newservice.Run, ev eventbus.OutboxEvent) error {
	answers, err := json.Marshal(n.Answers)
	if err != nil {
		return fmt.Errorf("encode answers of new service %s: %w", n.ID, err)
	}
	steps, err := json.Marshal(n.Steps)
	if err != nil {
		return fmt.Errorf("encode steps of new service %s: %w", n.ID, err)
	}
	return r.write(ctx, "create", n.ID, ev, func(q *sqlcgen.Queries) (int64, error) {
		if err := q.DeleteFinishedNewServices(ctx, sqlcgen.DeleteFinishedNewServicesParams{ProjectID: n.ProjectID, UserID: n.UserID}); err != nil {
			return 0, err
		}
		return 1, q.CreateNewService(ctx, sqlcgen.CreateNewServiceParams{
			ID: n.ID, ProjectID: n.ProjectID, UserID: n.UserID, Answers: string(answers), Steps: string(steps),
			CreatedAt: n.CreatedAt.UnixMilli(), UpdatedAt: n.UpdatedAt.UnixMilli(),
		})
	})
}

func (r *NewServicesRepo) Get(ctx context.Context, id string) (newservice.Run, error) {
	row, err := r.q.GetNewService(ctx, id)
	if err != nil {
		return newservice.Run{}, fmt.Errorf("new service %s: %w", id, notFoundIfNoRows(err))
	}
	return toNewService(row)
}

func (r *NewServicesRepo) ListUnfinished(ctx context.Context, projectID, userID string, limit int) ([]newservice.Run, error) {
	rows, err := r.q.ListUnfinishedNewServices(ctx, sqlcgen.ListUnfinishedNewServicesParams{ProjectID: projectID, UserID: userID, Max: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list unfinished new services of project %s: %w", projectID, err)
	}
	out := make([]newservice.Run, 0, len(rows))
	for _, row := range rows {
		n, err := toNewService(row)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (r *NewServicesRepo) Save(ctx context.Context, n newservice.Run, ev eventbus.OutboxEvent) error {
	steps, err := json.Marshal(n.Steps)
	if err != nil {
		return fmt.Errorf("encode steps of new service %s: %w", n.ID, err)
	}
	asked := int64(0)
	if !n.AskedAt.IsZero() {
		asked = n.AskedAt.UnixMilli()
	}
	return r.write(ctx, "save", n.ID, ev, func(q *sqlcgen.Queries) (int64, error) {
		return q.SaveNewService(ctx, sqlcgen.SaveNewServiceParams{Steps: string(steps), Finished: int64(boolInt(n.Finished())), AskedAt: asked, UpdatedAt: n.UpdatedAt.UnixMilli(), ID: n.ID})
	})
}

func (r *NewServicesRepo) Delete(ctx context.Context, id string, ev eventbus.OutboxEvent) error {
	return r.write(ctx, "delete", id, ev, func(q *sqlcgen.Queries) (int64, error) { return q.DeleteNewService(ctx, id) })
}

// write runs do and stores ev with it; a run that is gone is not found.
func (r *NewServicesRepo) write(ctx context.Context, what, id string, ev eventbus.OutboxEvent, do func(q *sqlcgen.Queries) (int64, error)) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := do(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("%s new service %s: %w", what, id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("%w: new service %s", apperrs.ErrNotFound, id)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func toNewService(row sqlcgen.NewService) (newservice.Run, error) {
	n := newservice.Run{
		ID: row.ID, ProjectID: row.ProjectID, UserID: row.UserID,
		CreatedAt: time.UnixMilli(row.CreatedAt).UTC(), UpdatedAt: time.UnixMilli(row.UpdatedAt).UTC(),
	}
	if row.AskedAt != 0 {
		n.AskedAt = time.UnixMilli(row.AskedAt).UTC()
	}
	if err := json.Unmarshal([]byte(row.Answers), &n.Answers); err != nil {
		return n, fmt.Errorf("decode answers of new service %s: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.Steps), &n.Steps); err != nil {
		return n, fmt.Errorf("decode steps of new service %s: %w", row.ID, err)
	}
	return n, nil
}
