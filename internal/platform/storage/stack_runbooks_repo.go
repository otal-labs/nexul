package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.RunbookRepo = (*StackRunbooksRepo)(nil)

// StackRunbooksRepo backs deploy.RunbookRepo: the stack_runbooks table, one row per doc linked to a stack.
type StackRunbooksRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackRunbooksRepo) List(ctx context.Context, stackID string) ([]deploy.Runbook, error) {
	rows, err := r.q.ListStackRunbooks(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list runbooks of stack %s: %w", stackID, err)
	}
	out := make([]deploy.Runbook, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.Runbook{DocID: row.ID, Title: row.Title, Snippet: row.Snippet})
	}
	return out, nil
}

func (r *StackRunbooksRepo) Bodies(ctx context.Context, docIDs []string) (map[string]string, error) {
	rows, err := r.q.ListStackRunbookBodies(ctx, idsJSON(docIDs))
	if err != nil {
		return nil, fmt.Errorf("read runbook bodies: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		md, err := richtext.ToMarkdown(row.Body)
		if err != nil {
			return nil, fmt.Errorf("read runbook %s as markdown: %w", row.ID, err)
		}
		out[row.ID] = md
	}
	return out, nil
}

func (r *StackRunbooksRepo) Add(ctx context.Context, stackID, docID string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).AddStackRunbook(ctx, sqlcgen.AddStackRunbookParams{StackID: stackID, DocID: docID, CreatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("link doc %s to stack %s: %w", docID, stackID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("link doc %s to stack %s: %w", docID, stackID, apperrs.ErrNotFound)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *StackRunbooksRepo) Announce(ctx context.Context, docID string, event func(*deploy.Stack) eventbus.OutboxEvent) (int, error) {
	rows, err := r.q.ListRunbookStacks(ctx, docID)
	if err != nil {
		return 0, fmt.Errorf("list stacks linking doc %s: %w", docID, err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	evts := make([]eventbus.OutboxEvent, len(rows))
	for i, row := range rows {
		evts[i] = event(&deploy.Stack{ID: row.ID, ProjectID: row.ProjectID.String})
	}
	return len(rows), r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error { return enqueueServicesOutbox(ctx, tx, evts) })
}

func (r *StackRunbooksRepo) Remove(ctx context.Context, stackID, docID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).RemoveStackRunbook(ctx, sqlcgen.RemoveStackRunbookParams{StackID: stackID, DocID: docID}); err != nil {
			return fmt.Errorf("unlink doc %s from stack %s: %w", docID, stackID, err)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}
