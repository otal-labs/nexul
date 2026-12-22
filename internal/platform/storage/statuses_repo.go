package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ workspace.StatusRepo = (*StatusesRepo)(nil)

// StatusesRepo implements workspace.StatusRepo; statuses use a stable id so a rename never rewrites tickets.
type StatusesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StatusesRepo) Create(ctx context.Context, s *workspace.Status, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateStatus(ctx, sqlcgen.CreateStatusParams{
			ID: s.ID, ProjectID: s.ProjectID, Name: s.Name, Position: int64(s.Position),
			Kind: string(s.Kind), Icon: string(s.Icon), CreatedAt: s.CreatedAt.Unix(), UpdatedAt: s.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert status %s: %w", s.ID, classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

func (r *StatusesRepo) Get(ctx context.Context, id string) (*workspace.Status, error) {
	row, err := r.q.GetStatus(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get status %s: %w", id, notFoundIfNoRows(err))
	}
	return toStatus(row), nil
}

func (r *StatusesRepo) ListByProject(ctx context.Context, projectID string) ([]*workspace.Status, error) {
	rows, err := r.q.ListStatusesByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list statuses for project %s: %w", projectID, err)
	}
	return toStatuses(rows), nil
}

func (r *StatusesRepo) Update(ctx context.Context, s *workspace.Status, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if s.Kind != workspace.StatusKindBacklog {
			if err := keepsABacklog(ctx, r.q.WithTx(tx), s.ID); err != nil {
				return err
			}
		}
		n, err := r.q.WithTx(tx).UpdateStatus(ctx, sqlcgen.UpdateStatusParams{
			Name: s.Name, Kind: string(s.Kind), Icon: string(s.Icon), UpdatedAt: s.UpdatedAt.Unix(), ID: s.ID,
		})
		if err != nil {
			return fmt.Errorf("update status %s: %w", s.ID, err)
		}
		if n == 0 {
			return fmt.Errorf("update status %s: %w", s.ID, apperrs.ErrNotFound)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Delete refuses a column holding tickets, counted in the same write, so a card moving in meanwhile is not left on no board.
func (r *StatusesRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		held, err := r.q.WithTx(tx).CountStatusTickets(ctx, id)
		if err != nil {
			return fmt.Errorf("delete status %s: %w", id, err)
		}
		if held > 0 {
			return fmt.Errorf("%w: status %s holds %d ticket(s); move them to another column first", apperrs.ErrConflict, id, held)
		}
		if err := keepsABacklog(ctx, r.q.WithTx(tx), id); err != nil {
			return err
		}
		n, err := r.q.WithTx(tx).DeleteStatus(ctx, id)
		if err != nil {
			return fmt.Errorf("delete status %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("delete status %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// keepsABacklog refuses to take a project's last backlog column away, asked inside the write so two at once cannot both pass.
func keepsABacklog(ctx context.Context, q *sqlcgen.Queries, id string) error {
	last, err := q.LeavesNoBacklog(ctx, id)
	if err != nil {
		return fmt.Errorf("backlog columns beside %s: %w", id, err)
	}
	if last != 0 {
		return fmt.Errorf("%w: this is the project's only backlog column, where new tickets land; add another one first", apperrs.ErrConflict)
	}
	return nil
}

func (r *StatusesRepo) Reorder(ctx context.Context, projectID string, ids []string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for i, id := range ids {
			n, err := q.ReorderStatusPosition(ctx, sqlcgen.ReorderStatusPositionParams{
				Position: int64(i), UpdatedAt: time.Now().Unix(), ID: id, ProjectID: projectID,
			})
			if err != nil {
				return fmt.Errorf("reorder status %s: %w", id, err)
			}
			if n == 0 {
				return fmt.Errorf("reorder status %s: %w", id, apperrs.ErrNotFound)
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

func (r *StatusesRepo) CountTickets(ctx context.Context, statusID string) (int, error) {
	n, err := r.q.CountStatusTickets(ctx, statusID)
	if err != nil {
		return 0, fmt.Errorf("count tickets in status %s: %w", statusID, err)
	}
	return int(n), nil
}

// Columns lists the project's status columns in board order; satisfies tickets' StatusStore seam.
func (r *StatusesRepo) Columns(ctx context.Context, projectID string) ([]tickets.Column, error) {
	rows, err := r.q.ListStatusesByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("columns of project %s: %w", projectID, err)
	}
	out := make([]tickets.Column, len(rows))
	for i, row := range rows {
		out[i] = tickets.Column{ID: row.ID, Name: row.Name}
	}
	return out, nil
}

// Name returns a status column's name; satisfies tickets' StatusStore seam.
func (r *StatusesRepo) Name(ctx context.Context, id string) (string, error) {
	row, err := r.q.GetStatus(ctx, id)
	if err != nil {
		return "", fmt.Errorf("name of status %s: %w", id, notFoundIfNoRows(err))
	}
	return row.Name, nil
}

// FirstStatus returns the project's first column in board order, backlog first; satisfies tickets' StatusStore seam.
func (r *StatusesRepo) FirstStatus(ctx context.Context, projectID string) (string, error) {
	rows, err := r.q.ListStatusesByProject(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("first status of project %s: %w", projectID, err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0].ID, nil
}

func toStatus(row sqlcgen.Status) *workspace.Status {
	return &workspace.Status{
		ID:        row.ID,
		ProjectID: row.ProjectID,
		Name:      row.Name,
		Position:  int(row.Position),
		Kind:      workspace.StatusKind(row.Kind),
		Icon:      workspace.StatusIcon(row.Icon),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}

func toStatuses(rows []sqlcgen.Status) []*workspace.Status {
	var out []*workspace.Status
	for _, row := range rows {
		out = append(out, toStatus(row))
	}
	return out
}
