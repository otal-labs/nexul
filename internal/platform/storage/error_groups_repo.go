package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/crashintake"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ crashintake.GroupRepo = (*ErrorGroupsRepo)(nil)

// ErrorGroupsRepo backs crashintake.GroupRepo: the error_dsns and error_groups tables.
type ErrorGroupsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *ErrorGroupsRepo) DSN(ctx context.Context, number int64) (crashintake.DSN, error) {
	row, err := r.q.GetErrorDSN(ctx, number)
	if err != nil {
		return crashintake.DSN{}, fmt.Errorf("get DSN %d: %w", number, notFoundIfNoRows(err))
	}
	return toDSN(row), nil
}

func (r *ErrorGroupsRepo) StackDSN(ctx context.Context, stackID string) (crashintake.DSN, error) {
	row, err := r.q.GetStackErrorDSN(ctx, stackID)
	if err != nil {
		return crashintake.DSN{}, fmt.Errorf("get DSN of stack %s: %w", stackID, notFoundIfNoRows(err))
	}
	return toDSN(row), nil
}

func (r *ErrorGroupsRepo) CreateDSN(ctx context.Context, d *crashintake.DSN) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		row, err := r.q.WithTx(tx).CreateErrorDSN(ctx, sqlcgen.CreateErrorDSNParams{StackID: d.StackID, PublicKey: d.PublicKey, CreatedAt: d.CreatedAt.Unix()})
		if err != nil {
			return fmt.Errorf("create DSN of stack %s: %w", d.StackID, classifyWriteErr(err))
		}
		d.Number = row.ID
		return nil
	})
}

func (r *ErrorGroupsRepo) DeleteDSN(ctx context.Context, stackID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := r.q.WithTx(tx).DeleteErrorDSN(ctx, stackID); err != nil {
			return fmt.Errorf("delete DSN of stack %s: %w", stackID, err)
		}
		return nil
	})
}

func (r *ErrorGroupsRepo) Record(ctx context.Context, g *crashintake.Group, allowNew bool, since time.Time, maxGroups int) (bool, error) {
	latest, err := json.Marshal(g.Latest)
	if err != nil {
		return false, fmt.Errorf("encode the event of group %s: %w", g.ID, err)
	}
	newID := g.ID
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.RecordErrorRepeat(ctx, sqlcgen.RecordErrorRepeatParams{LastSeen: g.LastSeen.Unix(), Level: g.Level,
			Latest: string(latest), StackID: g.StackID, Fingerprint: g.Fingerprint})
		if errors.Is(err, sql.ErrNoRows) && allowNew {
			row, err = r.insertGroup(ctx, q, g, string(latest), since, maxGroups)
		}
		if err != nil {
			return fmt.Errorf("record an event of group %s: %w", g.Fingerprint, notFoundIfNoRows(err))
		}
		*g, err = toGroup(row)
		return err
	})
	return err == nil && g.ID == newID, err
}

// insertGroup opens g unless its stack already keeps maxGroups seen since since; the serialized write makes the count
// and the insert one step.
func (r *ErrorGroupsRepo) insertGroup(ctx context.Context, q *sqlcgen.Queries, g *crashintake.Group, latest string, since time.Time, maxGroups int) (sqlcgen.ErrorGroup, error) {
	n, err := q.CountLiveErrorGroups(ctx, sqlcgen.CountLiveErrorGroupsParams{StackID: g.StackID, LastSeen: since.Unix()})
	if err != nil {
		return sqlcgen.ErrorGroup{}, err
	}
	if n >= int64(maxGroups) {
		return sqlcgen.ErrorGroup{}, crashintake.ErrStackFull
	}
	return q.RecordErrorEvent(ctx, sqlcgen.RecordErrorEventParams{ID: g.ID, StackID: g.StackID, Fingerprint: g.Fingerprint,
		Title: g.Title, Culprit: g.Culprit, Level: g.Level, FirstSeen: g.FirstSeen.Unix(), LastSeen: g.LastSeen.Unix(),
		Latest: latest, NotedAt: g.NotedAt.Unix(), FirstDeployID: deployID(g.FirstDeploy), FirstCommit: deployCommit(g.FirstDeploy)})
}

func deployID(d *crashintake.DeployRef) string {
	if d == nil {
		return ""
	}
	return d.ID
}

func deployCommit(d *crashintake.DeployRef) string {
	if d == nil {
		return ""
	}
	return d.Commit
}

func (r *ErrorGroupsRepo) Groups(ctx context.Context, stackID string, archived bool, since time.Time, w paging.Window) ([]crashintake.Group, int, error) {
	rows, err := r.q.ListErrorGroups(ctx, sqlcgen.ListErrorGroupsParams{StackID: stackID, Since: since.Unix(), Archived: int64(boolInt(archived)),
		Off: int64(w.Offset), Lim: int64(w.Limit)})
	if err != nil {
		return nil, 0, fmt.Errorf("list the groups of stack %s: %w", stackID, err)
	}
	total, err := r.q.CountErrorGroups(ctx, sqlcgen.CountErrorGroupsParams{StackID: stackID, Since: since.Unix(), Archived: int64(boolInt(archived))})
	if err != nil {
		return nil, 0, fmt.Errorf("count the groups of stack %s: %w", stackID, err)
	}
	out := make([]crashintake.Group, 0, len(rows))
	for _, row := range rows {
		g, err := toGroup(row)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, g)
	}
	return out, int(total), nil
}

func (r *ErrorGroupsRepo) Group(ctx context.Context, id string) (crashintake.Group, error) {
	row, err := r.q.GetErrorGroup(ctx, id)
	if err != nil {
		return crashintake.Group{}, fmt.Errorf("get error group %s: %w", id, notFoundIfNoRows(err))
	}
	return toGroup(row)
}

func (r *ErrorGroupsRepo) SetStatus(ctx context.Context, id, status string, resolvedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetErrorGroupStatus(ctx, sqlcgen.SetErrorGroupStatusParams{Status: status, ResolvedAt: resolvedAt.Unix(), ID: id})
		if err != nil {
			return fmt.Errorf("set status of error group %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("set status of error group %s: %w", id, apperrs.ErrNotFound)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *ErrorGroupsRepo) Regress(ctx context.Context, id string, d crashintake.DeployRef, evts ...eventbus.OutboxEvent) (bool, error) {
	var claimed bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RegressErrorGroup(ctx, sqlcgen.RegressErrorGroupParams{DeployID: d.ID, CommitSha: d.Commit, ID: id})
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return false, fmt.Errorf("reopen error group %s under deploy %s: %w", id, d.ID, err)
	}
	return claimed, nil
}

func (r *ErrorGroupsRepo) SetTicket(ctx context.Context, id, ticketID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetErrorGroupTicket(ctx, sqlcgen.SetErrorGroupTicketParams{TicketID: sql.NullString{String: ticketID, Valid: ticketID != ""}, ID: id})
		if err != nil {
			return fmt.Errorf("link error group %s to ticket %s: %w", id, ticketID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *ErrorGroupsRepo) ClaimNote(ctx context.Context, id string, at, due time.Time, evts ...eventbus.OutboxEvent) (bool, error) {
	var claimed bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).ClaimErrorGroupNote(ctx, sqlcgen.ClaimErrorGroupNoteParams{NotedAt: at.Unix(), ID: id, Due: due.Unix()})
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return false, fmt.Errorf("claim the count note of error group %s: %w", id, err)
	}
	return claimed, nil
}

func toDSN(row sqlcgen.ErrorDsn) crashintake.DSN {
	return crashintake.DSN{Number: row.ID, StackID: row.StackID, PublicKey: row.PublicKey, CreatedAt: time.Unix(row.CreatedAt, 0).UTC()}
}

func toGroup(row sqlcgen.ErrorGroup) (crashintake.Group, error) {
	g := crashintake.Group{ID: row.ID, StackID: row.StackID, Fingerprint: row.Fingerprint, Title: row.Title, Culprit: row.Culprit,
		Level: row.Level, Status: row.Status, Count: row.EventCount, FirstSeen: time.Unix(row.FirstSeen, 0).UTC(),
		LastSeen: time.Unix(row.LastSeen, 0).UTC(), TicketID: row.TicketID.String, NotedAt: time.Unix(row.NotedAt, 0).UTC(),
		ResolvedAt: time.Unix(row.ResolvedAt, 0).UTC()}
	if row.FirstDeployID != "" {
		g.FirstDeploy = &crashintake.DeployRef{ID: row.FirstDeployID, Commit: row.FirstCommit}
	}
	if row.RegressedDeployID != "" {
		g.RegressedIn = &crashintake.DeployRef{ID: row.RegressedDeployID, Commit: row.RegressedCommit}
	}
	if err := json.Unmarshal([]byte(row.Latest), &g.Latest); err != nil {
		return crashintake.Group{}, fmt.Errorf("decode the latest event of error group %s: %w", row.ID, err)
	}
	return g, nil
}
