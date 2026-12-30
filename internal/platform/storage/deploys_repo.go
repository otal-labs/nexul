package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.Repo = (*DeploysRepo)(nil)

type DeploysRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *DeploysRepo) Create(ctx context.Context, d *deploy.Deploy, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateDeploy(ctx, sqlcgen.CreateDeployParams{
			ID:   d.ID,
			Kind: string(d.Kind),
			// StackID is a real FK to stacks(id) (ON DELETE SET NULL): an empty value must be SQL NULL, not
			// the literal string "", or the constraint rejects every deploy created without one (nullString
			// always sets Valid:true and is for read-side lookup params, not this insert).
			StackID:     sql.NullString{String: d.StackID, Valid: d.StackID != ""},
			ServiceID:   d.ServiceID,
			Service:     d.Service,
			Target:      d.Target,
			Image:       d.Image,
			Status:      string(d.Status),
			Strategy:    string(d.Strategy),
			TriggeredBy: d.TriggeredBy,
			RuleID:      d.RuleID,
			RuleName:    d.RuleName,
			TicketID:    d.TicketID,
			PrNumber:    int64(d.PRNumber),
			CreatedAt:   d.CreatedAt.Unix(),
			UpdatedAt:   d.UpdatedAt.Unix(),
			Address:     d.Address,
			Ref:         d.Ref,
			Repository:  d.Repository,
		})
		if err != nil {
			return fmt.Errorf("insert deploy %s: %w", d.ID, classifyWriteErr(err))
		}
		if err := r.q.WithTx(tx).DropWaitingPushOf(ctx, sqlcgen.DropWaitingPushOfParams{StackID: d.StackID, Ref: d.Ref}); err != nil {
			return fmt.Errorf("drop the push deploy %s is of: %w", d.ID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// CancelRequested enqueues a cancel_requested outbox row; the runner reports back via status_changed.
func (r *DeploysRepo) CancelRequested(ctx context.Context, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload)
	})
}

func (r *DeploysRepo) GetByID(ctx context.Context, id string) (*deploy.Deploy, error) {
	row, err := r.q.GetDeploy(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get deploy %s: %w", id, notFoundIfNoRows(err))
	}
	return toDeploy(row), nil
}

func (r *DeploysRepo) List(ctx context.Context) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListDeploys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deploys: %w", err)
	}
	return toDeploys(rows), nil
}

// Page reads one window of the deploys f and scope keep, newest first, and how many they keep in all.
func (r *DeploysRepo) Page(ctx context.Context, f deploy.DeployFilter, scope deploy.DeployScope, w paging.Window) ([]*deploy.Deploy, int, error) {
	q := pageQuery{from: "deploys d LEFT JOIN stacks s ON s.id = d.stack_id", id: "d.id", order: "d.created_at DESC, d.id DESC"}
	if len(f.IDs) > 0 {
		q.where("d.id IN (SELECT value FROM json_each(?))", idsJSON(f.IDs))
	}
	if f.StackID != "" {
		q.where("d.stack_id = ?", f.StackID)
	}
	if f.Service != "" {
		q.where("d.service = ?", f.Service)
	}
	if f.Status != "" {
		q.where("d.status = ?", string(f.Status))
	}
	if f.WorkspaceID != "" {
		q.where("s.project_id IN (SELECT id FROM projects WHERE workspace_id = ?)", f.WorkspaceID)
	}
	if !scope.All {
		cond, args := stackReachClause(scope)
		q.where(cond, args...)
	}
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page deploys: %w", err)
	}
	if len(ids) == 0 {
		return []*deploy.Deploy{}, total, nil
	}
	rows, err := r.q.ListDeploysByIDs(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("page deploys: %w", err)
	}
	return inOrder(ids, toDeploys(rows), func(d *deploy.Deploy) string { return d.ID }), total, nil
}

// stackReachClause keeps the deploys of the stacks scope reaches, with the stack rules' clauses only when rules turn
// something, so an unturned scope uses the project index; a branch deployment answers to its base stack.
func stackReachClause(scope deploy.DeployScope) (string, []any) {
	cond, args := projectStackClause(permissions.StackReach{ProjectIDs: scope.ProjectIDs, Allowed: scope.Allowed, Denied: scope.Denied})
	// A deleted stack's deploys have no machine left to filter by, so they follow Anywhere alone.
	instance := "(COALESCE(s.project_id, '') = '' AND ? AND (s.id IS NULL OR ? OR s.machine IN (SELECT name FROM machines WHERE id IN (SELECT value FROM json_each(?)))))"
	return "(" + cond + " OR " + instance + ")", append(args, scope.Anywhere, scope.AllMachines, idsJSON(scope.Machines))
}

// projectStackClause keeps the stacks reach reaches, every one of them in a project.
func projectStackClause(reach permissions.StackReach) (string, []any) {
	cond, args := "s.project_id IN (SELECT value FROM json_each(?))", []any{idsJSON(reach.ProjectIDs)}
	if len(reach.Allowed)+len(reach.Denied) == 0 {
		return cond, args
	}
	ruled := "COALESCE(NULLIF(s.derived_from, ''), s.id)"
	return `((` + cond + ` AND ` + ruled + ` NOT IN (SELECT value FROM json_each(?))) OR ` + ruled + ` IN (SELECT value FROM json_each(?)))`,
		append(args, idsJSON(reach.Denied), idsJSON(reach.Allowed))
}

func (r *DeploysRepo) ListByService(ctx context.Context, service string) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListDeploysByService(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("list deploys for service %s: %w", service, err)
	}
	return toDeploys(rows), nil
}

func (r *DeploysRepo) ListByStackID(ctx context.Context, stackID string) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListDeploysByStackID(ctx, nullString(stackID))
	if err != nil {
		return nil, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	return toDeploys(rows), nil
}

func (r *DeploysRepo) ListRecentByStackID(ctx context.Context, stackID string, limit int) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListRecentDeploysByStackID(ctx, sqlcgen.ListRecentDeploysByStackIDParams{StackID: nullString(stackID), Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list recent deploys for stack %s: %w", stackID, err)
	}
	return toDeploys(rows), nil
}

func (r *DeploysRepo) LatestByStackIDs(ctx context.Context, stackIDs []string) (map[string]*deploy.Deploy, error) {
	rows, err := r.q.ListLatestDeploys(ctx, idsJSON(stackIDs))
	if err != nil {
		return nil, fmt.Errorf("latest deploys of %d stacks: %w", len(stackIDs), err)
	}
	out := make(map[string]*deploy.Deploy, len(rows))
	for _, row := range rows {
		d := toDeploy(row.Deploy)
		out[d.StackID] = d
	}
	return out, nil
}

func (r *DeploysRepo) ListByStatus(ctx context.Context, status deploy.Status) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListDeploysByStatus(ctx, string(status))
	if err != nil {
		return nil, fmt.Errorf("list deploys with status %s: %w", status, err)
	}
	return toDeploys(rows), nil
}

// HasActive reports whether the stack has a pending or running deploy.
func (r *DeploysRepo) HasActive(ctx context.Context, stackID string) (bool, error) {
	n, err := r.q.CountActiveDeploys(ctx, nullString(stackID))
	if err != nil {
		return false, fmt.Errorf("check active deploys for stack %s: %w", stackID, err)
	}
	return n > 0, nil
}

// LastHealthy returns the most recent healthy deploy of a stack, which
// carries the image a rollback redeploys.
func (r *DeploysRepo) LastHealthy(ctx context.Context, stackID string) (*deploy.Deploy, error) {
	row, err := r.q.LastHealthyDeploy(ctx, nullString(stackID))
	if err != nil {
		return nil, fmt.Errorf("last healthy deploy for stack %s: %w", stackID, notFoundIfNoRows(err))
	}
	return toDeploy(row), nil
}

// StartedOn lists the machines on which a deploy of the stack started containers.
func (r *DeploysRepo) StartedOn(ctx context.Context, stackID string) ([]deploy.StartedOn, error) {
	rows, err := r.q.StackStartedOn(ctx, nullString(stackID))
	if err != nil {
		return nil, fmt.Errorf("where stack %s was deployed: %w", stackID, err)
	}
	out := make([]deploy.StartedOn, len(rows))
	for i, row := range rows {
		out[i] = deploy.StartedOn{Machine: row.Target, Last: time.Unix(row.LastAt, 0).UTC()}
	}
	return out, nil
}

// HasStarted reports whether a deploy of the stack, or of a branch copy of it, started containers or may be about to.
func (r *DeploysRepo) HasStarted(ctx context.Context, stackID string) (bool, error) {
	has, err := r.q.StackHasStarted(ctx, stackID)
	if err != nil {
		return false, fmt.Errorf("what deploys of stack %s started: %w", stackID, err)
	}
	return has != 0, nil
}

func (r *DeploysRepo) SetOldServes(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDeployOldServes(ctx, id)
		return affectedOne(n, err, "set that deploy %s left the old version up", id)
	})
}

// RollbackTarget returns the healthy deploy a rollback of the stack goes back to.
func (r *DeploysRepo) RollbackTarget(ctx context.Context, stackID string) (*deploy.Deploy, error) {
	row, err := r.q.RollbackDeploy(ctx, nullString(stackID))
	if err != nil {
		return nil, fmt.Errorf("deploy to roll stack %s back to: %w", stackID, notFoundIfNoRows(err))
	}
	return toDeploy(row), nil
}

// HealthyBeforeVersion returns the healthy deploy a rollback goes back to while version is up.
func (r *DeploysRepo) HealthyBeforeVersion(ctx context.Context, stackID, version string) (*deploy.Deploy, error) {
	row, err := r.q.HealthyDeployBeforeVersion(ctx, sqlcgen.HealthyDeployBeforeVersionParams{StackID: nullString(stackID), Version: version})
	if err != nil {
		return nil, fmt.Errorf("healthy deploy of stack %s before %s: %w", stackID, version, notFoundIfNoRows(err))
	}
	return toDeploy(row), nil
}

// HealthyAt returns the stack's newest deploy that had gone healthy by at, the one live then.
func (r *DeploysRepo) HealthyAt(ctx context.Context, stackID string, at time.Time) (*deploy.Deploy, error) {
	row, err := r.q.HealthyDeployAt(ctx, sqlcgen.HealthyDeployAtParams{StackID: nullString(stackID), UpdatedAt: at.Unix()})
	if err != nil {
		return nil, fmt.Errorf("deploy of stack %s live at %s: %w", stackID, at.Format(time.RFC3339), notFoundIfNoRows(err))
	}
	return toDeploy(row), nil
}

func (r *DeploysRepo) UpdateStatus(ctx context.Context, id string, status deploy.Status, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UpdateDeployStatus(ctx, sqlcgen.UpdateDeployStatusParams{
			Status: string(status), UpdatedAt: time.Now().Unix(), ID: id,
		})
		if err := affectedOne(n, err, "update deploy %s status", id); err != nil {
			return err
		}
		if err := settleStackTokens(ctx, r.q.WithTx(tx), id, status); err != nil {
			return fmt.Errorf("settle the nexul tokens of deploy %s: %w", id, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SetAddress records the runner-reported docker-network address on a deploy.
func (r *DeploysRepo) SetAddress(ctx context.Context, id, address string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDeployAddress(ctx, sqlcgen.SetDeployAddressParams{
			Address: address, UpdatedAt: time.Now().Unix(), ID: id,
		})
		return affectedOne(n, err, "set deploy %s address", id)
	})
}

func (r *DeploysRepo) SetBuiltWith(ctx context.Context, id, builtWith string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDeployBuiltWith(ctx, sqlcgen.SetDeployBuiltWithParams{
			BuiltWith: builtWith, UpdatedAt: time.Now().Unix(), ID: id,
		})
		return affectedOne(n, err, "set what built deploy %s", id)
	})
}

func (r *DeploysRepo) SetCommit(ctx context.Context, id, commit string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDeployCommit(ctx, sqlcgen.SetDeployCommitParams{
			CommitSha: commit, UpdatedAt: time.Now().Unix(), ID: id,
		})
		return affectedOne(n, err, "set deploy %s commit", id)
	})
}

// AppendLogLines inserts one row per line inside one transaction; the deploy FK maps a missing deploy onto
// ErrNotFound, since the only constraint the insert can violate is that one.
func (r *DeploysRepo) AppendLogLines(ctx context.Context, id string, lines []deploy.LogLine, evts ...eventbus.OutboxEvent) error {
	if len(lines) == 0 {
		return nil
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, l := range lines {
			err := q.InsertDeployLogLine(ctx, sqlcgen.InsertDeployLogLineParams{DeployID: id, Ts: l.TS, Phase: l.Phase, Line: l.Text})
			if err == nil {
				continue
			}
			if errors.Is(classifyWriteErr(err), apperrs.ErrConflict) {
				return fmt.Errorf("append deploy %s log: %w", id, apperrs.ErrNotFound)
			}
			return fmt.Errorf("append deploy %s log: %w", id, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func insertOutboxRows(ctx context.Context, tx *sql.Tx, evts []eventbus.OutboxEvent) error {
	for _, evt := range evts {
		if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
			return err
		}
	}
	return nil
}

func (r *DeploysRepo) ListLogLines(ctx context.Context, id string, after int64) ([]deploy.LogLine, error) {
	rows, err := r.q.ListDeployLogLines(ctx, sqlcgen.ListDeployLogLinesParams{DeployID: id, Seq: after})
	if err != nil {
		return nil, fmt.Errorf("list deploy %s log: %w", id, err)
	}
	out := make([]deploy.LogLine, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.LogLine{Seq: row.Seq, TS: row.Ts, Phase: row.Phase, Text: row.Line})
	}
	return out, nil
}

// ListLogTail reads the newest limit lines of a deploy's log, returned oldest first, and the log's full length.
func (r *DeploysRepo) ListLogTail(ctx context.Context, id string, limit int) ([]deploy.LogLine, int, error) {
	rows, err := r.q.ListDeployLogTail(ctx, sqlcgen.ListDeployLogTailParams{DeployID: id, Limit: int64(limit)})
	if err != nil {
		return nil, 0, fmt.Errorf("list deploy %s log tail: %w", id, err)
	}
	total, err := r.q.CountDeployLogLines(ctx, id)
	if err != nil {
		return nil, 0, fmt.Errorf("count deploy %s log: %w", id, err)
	}
	out := make([]deploy.LogLine, len(rows))
	for i, row := range rows {
		out[len(rows)-1-i] = deploy.LogLine{Seq: row.Seq, TS: row.Ts, Phase: row.Phase, Text: row.Line}
	}
	return out, int(total), nil
}

func toDeploy(row sqlcgen.Deploy) *deploy.Deploy {
	d := &deploy.Deploy{
		ID:          row.ID,
		Kind:        deploy.Kind(row.Kind),
		StackID:     row.StackID.String,
		ServiceID:   row.ServiceID,
		Service:     row.Service,
		Target:      row.Target,
		Image:       row.Image,
		Status:      deploy.Status(row.Status),
		Strategy:    deploy.Strategy(row.Strategy),
		Address:     row.Address,
		Ref:         row.Ref,
		Commit:      row.CommitSha,
		Repository:  row.Repository,
		BuiltWith:   row.BuiltWith,
		TriggeredBy: row.TriggeredBy,
		RuleID:      row.RuleID,
		RuleName:    row.RuleName,
		TicketID:    row.TicketID,
		PRNumber:    int(row.PrNumber),
		CreatedAt:   time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt:   time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if d.Kind == "" {
		d.Kind = deploy.KindDeploy
	}
	return d
}

func toDeploys(rows []sqlcgen.Deploy) []*deploy.Deploy {
	var out []*deploy.Deploy
	for _, row := range rows {
		out = append(out, toDeploy(row))
	}
	return out
}

func (r *DeploysRepo) Orphaned(ctx context.Context) ([]*deploy.Deploy, error) {
	rows, err := r.q.ListOrphanedDeploys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list orphaned deploys: %w", err)
	}
	return toDeploys(rows), nil
}

func (r *DeploysRepo) DropEndedRequests(ctx context.Context) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DropEndedDeployRequests(ctx); err != nil {
			return fmt.Errorf("drop requests of ended deploys: %w", err)
		}
		return nil
	})
}
