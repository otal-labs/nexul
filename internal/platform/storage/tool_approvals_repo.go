package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ auth.ApprovalStore = (*ToolApprovalsRepo)(nil)

// ToolApprovalsRepo keeps the approvals a token's ask-first calls wait on (ADR 0236).
type ToolApprovalsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *ToolApprovalsRepo) Ask(ctx context.Context, a auth.Approval, now time.Time, max int, event func(first bool) eventbus.OutboxEvent) (*auth.Approval, auth.AskResult, error) {
	var open *auth.Approval
	result := auth.AskOpen
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		key := sqlcgen.GetPendingToolApprovalParams{TokenID: a.TokenID, Tool: a.Tool, ArgumentsHash: a.ArgumentsHash}
		n, err := q.ExpireToolApprovals(ctx, sqlcgen.ExpireToolApprovalsParams{TokenID: a.TokenID, Tool: a.Tool, ArgumentsHash: a.ArgumentsHash, Now: now.Unix()})
		if err != nil {
			return fmt.Errorf("expire approvals: %w", err)
		}
		if n > 0 {
			result = auth.AskExpired
			return nil
		}
		row, err := q.GetPendingToolApproval(ctx, key)
		if err == nil {
			open = toApproval(sqlcgen.GetToolApprovalRow(row))
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("get pending approval: %w", err)
		}
		waiting, err := q.CountOpenToolApprovals(ctx, sqlcgen.CountOpenToolApprovalsParams{TokenID: a.TokenID, Now: now.Unix()})
		if err != nil {
			return fmt.Errorf("count waiting approvals: %w", err)
		}
		if waiting >= int64(max) {
			result = auth.AskFull
			return nil
		}
		if _, err := q.InsertToolApproval(ctx, sqlcgen.InsertToolApprovalParams{
			ID: a.ID, TokenID: a.TokenID, UserID: a.UserID, Tool: a.Tool, Arguments: string(a.Arguments),
			ArgumentsHash: a.ArgumentsHash, CreatedAt: a.CreatedAt.Unix(), ExpiresAt: a.ExpiresAt.Unix(),
		}); err != nil {
			return fmt.Errorf("insert approval: %w", classifyWriteErr(err))
		}
		row, err = q.GetPendingToolApproval(ctx, key)
		if err != nil {
			return fmt.Errorf("get pending approval: %w", notFoundIfNoRows(err))
		}
		open = toApproval(sqlcgen.GetToolApprovalRow(row))
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{event(waiting == 0)})
	})
	return open, result, err
}

func (r *ToolApprovalsRepo) Use(ctx context.Context, tokenID, tool, argumentsHash string, now time.Time) (bool, error) {
	var used bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UseToolApproval(ctx, sqlcgen.UseToolApprovalParams{
			Now: sql.NullInt64{Int64: now.Unix(), Valid: true}, TokenID: tokenID, Tool: tool, ArgumentsHash: argumentsHash,
		})
		if err != nil {
			return fmt.Errorf("use approval: %w", err)
		}
		used = n > 0
		return nil
	})
	return used, err
}

func (r *ToolApprovalsRepo) TakeDenied(ctx context.Context, tokenID, tool, argumentsHash string, now time.Time) (string, bool, error) {
	var reason string
	var found bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		got, err := r.q.WithTx(tx).TakeDeniedToolApproval(ctx, sqlcgen.TakeDeniedToolApprovalParams{
			Now: sql.NullInt64{Int64: now.Unix(), Valid: true}, TokenID: tokenID, Tool: tool, ArgumentsHash: argumentsHash,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("take denied approval: %w", err)
		}
		reason, found = got, true
		return nil
	})
	return reason, found, err
}

func (r *ToolApprovalsRepo) Get(ctx context.Context, id string) (*auth.Approval, error) {
	row, err := r.q.GetToolApproval(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get approval %s: %w", id, notFoundIfNoRows(err))
	}
	return toApproval(row), nil
}

func (r *ToolApprovalsRepo) Decide(ctx context.Context, id, userID string, status auth.ApprovalStatus, reason string, now, useBy time.Time, evts ...eventbus.OutboxEvent) (bool, error) {
	var decided bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DecideToolApproval(ctx, sqlcgen.DecideToolApprovalParams{
			Status: string(status), Reason: reason, DecidedBy: userID, DecidedAt: sql.NullInt64{Int64: now.Unix(), Valid: true},
			UseBy: useBy.Unix(), ID: id, UserID: userID, Now: now.Unix(),
		})
		if err != nil {
			return fmt.Errorf("decide approval %s: %w", id, err)
		}
		if n == 0 {
			return nil
		}
		decided = true
		return insertOutboxRows(ctx, tx, evts)
	})
	return decided, err
}

func (r *ToolApprovalsRepo) DenyWaiting(ctx context.Context, tokenID, userID, reason string, now time.Time, event func(auth.Approval) eventbus.OutboxEvent) (int, error) {
	var denied int
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		rows, err := r.q.WithTx(tx).DenyWaitingToolApprovals(ctx, sqlcgen.DenyWaitingToolApprovalsParams{
			Reason: reason, UserID: userID, DecidedAt: sql.NullInt64{Int64: now.Unix(), Valid: true}, Now: now.Unix(), TokenID: tokenID,
		})
		if err != nil {
			return fmt.Errorf("deny waiting approvals of token %s: %w", tokenID, err)
		}
		evts := make([]eventbus.OutboxEvent, 0, len(rows))
		for _, row := range rows {
			evts = append(evts, event(auth.Approval{ID: row.ID, TokenID: tokenID, UserID: userID, Tool: row.Tool, Status: auth.ApprovalDenied, Reason: reason}))
		}
		denied = len(rows)
		return insertOutboxRows(ctx, tx, evts)
	})
	return denied, err
}

func (r *ToolApprovalsRepo) List(ctx context.Context, userID, tokenID string, waitingOnly bool, now time.Time, w paging.Window) ([]auth.Approval, int, error) {
	var waiting int64
	if waitingOnly {
		waiting = 1
	}
	rows, err := r.q.ListToolApprovals(ctx, sqlcgen.ListToolApprovalsParams{
		UserID: userID, TokenID: tokenID, WaitingOnly: waiting, Now: now.Unix(), Lim: int64(w.Limit), Off: int64(w.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list approvals: %w", err)
	}
	total, err := r.q.CountToolApprovals(ctx, sqlcgen.CountToolApprovalsParams{UserID: userID, TokenID: tokenID, WaitingOnly: waiting, Now: now.Unix()})
	if err != nil {
		return nil, 0, fmt.Errorf("count approvals: %w", err)
	}
	out := make([]auth.Approval, 0, len(rows))
	for _, row := range rows {
		out = append(out, *toApproval(sqlcgen.GetToolApprovalRow(row)))
	}
	return out, int(total), nil
}

func toApproval(row sqlcgen.GetToolApprovalRow) *auth.Approval {
	return &auth.Approval{
		ID: row.ID, TokenID: row.TokenID, TokenName: row.TokenName, UserID: row.UserID, Tool: row.Tool,
		Arguments: json.RawMessage(row.Arguments), ArgumentsHash: row.ArgumentsHash, Status: auth.ApprovalStatus(row.Status),
		Reason: row.Reason, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC(),
		DecidedAt: unixPtrFromNull(row.DecidedAt), UsedAt: unixPtrFromNull(row.UsedAt),
	}
}
