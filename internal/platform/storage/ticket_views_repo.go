package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.ViewRepo = (*TicketsRepo)(nil)

func (r *TicketsRepo) CreateView(ctx context.Context, v *tickets.View, evts ...eventbus.OutboxEvent) error {
	filter, err := json.Marshal(v.Filter)
	if err != nil {
		return fmt.Errorf("encode view filter: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateTicketView(ctx, sqlcgen.CreateTicketViewParams{
			ID: v.ID, ProjectID: v.ProjectID, OwnerID: v.OwnerID, Name: v.Name, Shared: boolToInt(v.Shared), Filter: string(filter),
			CreatedAt: v.CreatedAt.Unix(), UpdatedAt: v.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert view %s: %w", v.ID, classifyWriteErr(err))
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func (r *TicketsRepo) GetView(ctx context.Context, id string) (*tickets.View, error) {
	row, err := r.q.GetTicketView(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get view %s: %w", id, notFoundIfNoRows(err))
	}
	return toView(sqlcgen.ListTicketViewsRow(row))
}

func (r *TicketsRepo) ListViews(ctx context.Context, projectID, ownerID string) ([]*tickets.View, error) {
	rows, err := r.q.ListTicketViews(ctx, sqlcgen.ListTicketViewsParams{ProjectID: projectID, OwnerID: ownerID})
	if err != nil {
		return nil, fmt.Errorf("list views: %w", err)
	}
	out := make([]*tickets.View, 0, len(rows))
	for _, row := range rows {
		v, err := toView(row)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	// sqlc cannot bind owner_id inside ORDER BY, so the owner's views are moved first here, keeping name order.
	slices.SortStableFunc(out, func(a, b *tickets.View) int {
		return cmp.Compare(boolToInt(a.OwnerID != ownerID), boolToInt(b.OwnerID != ownerID))
	})
	return out, nil
}

func (r *TicketsRepo) UpdateView(ctx context.Context, id string, change tickets.ViewChange) (*tickets.View, error) {
	var v *tickets.View
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetTicketView(ctx, id)
		if err != nil {
			return fmt.Errorf("update view %s: %w", id, notFoundIfNoRows(err))
		}
		if v, err = toView(sqlcgen.ListTicketViewsRow(row)); err != nil {
			return err
		}
		evts, err := change(v)
		if err != nil {
			return err
		}
		filter, err := json.Marshal(v.Filter)
		if err != nil {
			return fmt.Errorf("encode view filter: %w", err)
		}
		if _, err := q.UpdateTicketView(ctx, sqlcgen.UpdateTicketViewParams{
			Name: v.Name, Shared: boolToInt(v.Shared), Filter: string(filter), UpdatedAt: v.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return fmt.Errorf("update view %s: %w", id, classifyWriteErr(err))
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (r *TicketsRepo) DeleteView(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteTicketView(ctx, id)
		if err := affectedOne(n, err, "delete view %s", id); err != nil {
			return err
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

func toView(row sqlcgen.ListTicketViewsRow) (*tickets.View, error) {
	v := &tickets.View{
		ID: row.ID, ProjectID: row.ProjectID, OwnerID: row.OwnerID, OwnerLogin: row.OwnerLogin, Name: row.Name, Shared: row.Shared != 0,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if err := json.Unmarshal([]byte(row.Filter), &v.Filter); err != nil {
		return nil, fmt.Errorf("decode view %s filter: %w", row.ID, err)
	}
	v.Filter = v.Filter.WithLists()
	return v, nil
}

// blockedTickets is the tickets still waiting on a blocker the caller can read that is neither finished nor done; it
// binds whether the caller reads every project, then the projects they read.
const blockedTickets = `SELECT l.ticket_id FROM ticket_links l JOIN tickets b ON b.id = l.target_id LEFT JOIN statuses st ON st.id = b.status
	WHERE l.kind = 'blocked_by' AND COALESCE(st.kind, '') != 'done' AND b.finished_at IS NULL AND (? OR b.project_id IN (SELECT value FROM json_each(?)))`

// keyPrefix is what the board's text filter strips to read "web-12" as ticket number 12.
var keyPrefix = regexp.MustCompile(`^[a-z][a-z0-9]*-`)

// saved narrows the page to a saved view's filter, matching as the board does (web/src/hooks/useBoardFilters.tsx).
func (q *pageQuery) saved(v tickets.ViewFilter, scope tickets.TicketScope, readable string) {
	q.onBoard(tickets.TicketFilter{CategoryID: v.CategoryID})
	if len(v.StatusIDs) > 0 {
		q.where("t.status IN (SELECT value FROM json_each(?))", idsJSON(v.StatusIDs))
	}
	if len(v.Labels) > 0 {
		q.where("t.id IN (SELECT ticket_id FROM ticket_labels WHERE label IN (SELECT value FROM json_each(?)))", idsJSON(v.Labels))
	}
	if v.TypeID != "" {
		q.where("t.type_id = ?", v.TypeID)
	}
	if len(v.Developers) > 0 {
		q.where("t.developer IN (SELECT value FROM json_each(?))", idsJSON(v.Developers))
	}
	if v.Unblocked {
		q.where("t.id NOT IN ("+blockedTickets+")", scope.All, readable)
	}
	q.prioritized(v.Priorities, false)
	if search := strings.ToLower(strings.TrimSpace(v.Search)); search != "" {
		// shortcut: SQLite's lower() folds ASCII only, so a non-ASCII title matches case-sensitively; an ICU build would fold it.
		q.where("(instr(lower(t.title), ?) > 0 OR CAST(t.number AS TEXT) = ?)", search, keyPrefix.ReplaceAllString(search, ""))
	}
}
