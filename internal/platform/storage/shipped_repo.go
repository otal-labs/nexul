package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/workspace"
)

// ShippedRepo reads what shipped in a window and keeps who gets the weekly digest (ADR 0247).
type ShippedRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func shippedArgs(projectIDs []string, w workspace.ShippedWindow) (string, sql.NullInt64, sql.NullInt64) {
	return idsJSON(projectIDs), sql.NullInt64{Int64: w.Since.Unix(), Valid: true}, sql.NullInt64{Int64: w.Until.Unix(), Valid: true}
}

// ShippedTickets reads the newest limit tickets that shipped, each with its linked pull requests in one more read, and how
// many shipped in all.
func (r *ShippedRepo) ShippedTickets(ctx context.Context, projectIDs []string, w workspace.ShippedWindow, limit int) ([]workspace.ShippedTicket, int, error) {
	ids, since, until := shippedArgs(projectIDs, w)
	rows, err := r.q.ListShippedTickets(ctx, sqlcgen.ListShippedTicketsParams{ProjectIds: ids, Since: since, Until: until, PageLimit: int64(limit)})
	if err != nil {
		return nil, 0, fmt.Errorf("list shipped tickets: %w", err)
	}
	if len(rows) == 0 {
		return []workspace.ShippedTicket{}, 0, nil
	}
	ticketIDs := make([]string, len(rows))
	for i, row := range rows {
		ticketIDs[i] = row.ID
	}
	links, err := r.q.ListTicketPRLinksBatch(ctx, ticketIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("pull requests of shipped tickets: %w", err)
	}
	prs := map[string][]workspace.ShippedPR{}
	for _, l := range links {
		prs[l.TicketID] = append(prs[l.TicketID], workspace.ShippedPR{Owner: l.PrOwner, Repo: l.PrRepo, Number: int(l.PrNumber), Title: l.PrTitle, State: l.PrState})
	}
	out := make([]workspace.ShippedTicket, len(rows))
	for i, row := range rows {
		out[i] = workspace.ShippedTicket{
			ID: row.ID, Number: int(row.Number), Title: row.Title, ShippedAt: time.Unix(row.ShippedAt, 0).UTC(),
			PullRequests: prs[row.ID],
		}
	}
	return out, int(rows[0].Total), nil
}

// shippedDeploysWhere keeps the deploys of base stacks in projectIDs that stacks reaches, started in w and ended healthy
// or failed. hand-written: sqlc cannot express the stack rules' optional clause; idx_deploys_stack_created serves it.
func shippedDeploysWhere(projectIDs []string, stacks permissions.StackReach, w workspace.ShippedWindow) (string, []any) {
	reach, args := stackReachClause(deploy.DeployScope{ProjectIDs: stacks.ProjectIDs, Allowed: stacks.Allowed, Denied: stacks.Denied})
	where := `d.kind <> 'build' AND d.status IN ('healthy', 'failed') AND d.created_at >= ? AND d.created_at < ?
	AND s.derived_from = '' AND s.project_id IN (SELECT value FROM json_each(?)) AND ` + reach
	return where, append([]any{w.Since.Unix(), w.Until.Unix(), idsJSON(projectIDs)}, args...)
}

// ShippedDeploys reads the newest limit deploys that ended in w, with their stack's name.
func (r *ShippedRepo) ShippedDeploys(ctx context.Context, projectIDs []string, stacks permissions.StackReach, w workspace.ShippedWindow, limit int) ([]workspace.ShippedDeploy, error) {
	where, args := shippedDeploysWhere(projectIDs, stacks, w)
	rows, err := r.db.QueryContext(ctx, `SELECT d.id, s.id, s.name, s.project_id, d.status, d.ref, d.commit_sha, d.updated_at
	FROM deploys d JOIN stacks s ON s.id = d.stack_id WHERE `+where+` ORDER BY d.created_at DESC, d.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("list shipped deploys: %w", err)
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read; closing read-only rows loses nothing
	out := []workspace.ShippedDeploy{}
	for rows.Next() {
		var d workspace.ShippedDeploy
		var at int64
		if err := rows.Scan(&d.ID, &d.StackID, &d.StackName, &d.ProjectID, &d.Status, &d.Ref, &d.CommitSHA, &at); err != nil {
			return nil, fmt.Errorf("scan shipped deploy: %w", err)
		}
		d.At = time.Unix(at, 0).UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// ShippedCounts counts both sections per project in two statements, whatever the number of projects.
func (r *ShippedRepo) ShippedCounts(ctx context.Context, ticketProjects, deployProjects []string, stacks permissions.StackReach, w workspace.ShippedWindow) (map[string]workspace.ShippedCount, error) {
	out := map[string]workspace.ShippedCount{}
	if len(ticketProjects) > 0 {
		ids, since, until := shippedArgs(ticketProjects, w)
		rows, err := r.q.CountShippedTickets(ctx, sqlcgen.CountShippedTicketsParams{ProjectIds: ids, Since: since, Until: until})
		if err != nil {
			return nil, fmt.Errorf("count shipped tickets: %w", err)
		}
		for _, row := range rows {
			c := out[row.ProjectID]
			c.Tickets = int(row.Shipped)
			out[row.ProjectID] = c
		}
	}
	if len(deployProjects) == 0 {
		return out, nil
	}
	where, args := shippedDeploysWhere(deployProjects, stacks, w)
	rows, err := r.db.QueryContext(ctx, `SELECT s.project_id, COUNT(*) FROM deploys d JOIN stacks s ON s.id = d.stack_id WHERE `+where+` GROUP BY s.project_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("count shipped deploys: %w", err)
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read; closing read-only rows loses nothing
	for rows.Next() {
		var projectID string
		var n int
		if err := rows.Scan(&projectID, &n); err != nil {
			return nil, fmt.Errorf("scan shipped deploy count: %w", err)
		}
		c := out[projectID]
		c.Deploys = n
		out[projectID] = c
	}
	return out, rows.Err()
}

func (r *ShippedRepo) ShippedDigestOn(ctx context.Context, userID string) (bool, error) {
	_, err := r.q.GetShippedDigest(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("shipped digest of %s: %w", userID, err)
	}
	return true, nil
}

func (r *ShippedRepo) SetShippedDigest(ctx context.Context, userID string, on bool, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.AddShippedDigest(ctx, userID)
		if !on {
			err = q.DeleteShippedDigest(ctx, userID)
		}
		if err != nil {
			return fmt.Errorf("set shipped digest of %s: %w", userID, classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *ShippedRepo) ShippedDigestReaders(ctx context.Context) ([]workspace.ShippedReader, error) {
	rows, err := r.q.ListShippedDigestReaders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list shipped digest readers: %w", err)
	}
	out := make([]workspace.ShippedReader, len(rows))
	for i, row := range rows {
		out[i] = workspace.ShippedReader{UserID: row.UserID, Timezone: row.Timezone, SentThrough: time.Unix(row.SentThrough, 0).UTC()}
	}
	return out, nil
}

func (r *ShippedRepo) MarkShippedDigest(ctx context.Context, userID string, through time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetShippedDigestSentThrough(ctx, sqlcgen.SetShippedDigestSentThroughParams{UserID: userID, Through: through.Unix()}); err != nil {
			return fmt.Errorf("mark shipped digest of %s: %w", userID, err)
		}
		return nil
	})
}
