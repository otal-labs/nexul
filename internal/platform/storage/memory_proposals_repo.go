package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

func (r *MemoriesRepo) InsertProposal(ctx context.Context, p *memories.Proposal, maxOpen int, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		open, err := q.CountOpenMemoryProposals(ctx, sqlcgen.CountOpenMemoryProposalsParams{ProjectID: p.ProjectID, ExpiresAt: p.ProposedAt.Unix()})
		if err != nil {
			return fmt.Errorf("count open memory proposals for project %s: %w", p.ProjectID, err)
		}
		if open >= int64(maxOpen) {
			return memories.ErrProposalCap
		}
		err = q.InsertMemoryProposal(ctx, sqlcgen.InsertMemoryProposalParams{
			ID: p.ID, WorkspaceID: p.WorkspaceID, ProjectID: p.ProjectID, TicketID: p.TicketID, TicketKey: p.TicketKey,
			Title: p.Title, WhenToUse: p.WhenToUse, Body: p.Body, Evidence: p.Evidence, ProposedBy: p.ProposedBy,
			ProposedVia: p.ProposedVia, ProposedAt: p.ProposedAt.Unix(), ExpiresAt: p.ExpiresAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert memory proposal %s: %w", p.ID, classifyWriteErr(err))
		}
		return enqueueMemoriesOutbox(ctx, tx, evts)
	})
}

func (r *MemoriesRepo) GetProposal(ctx context.Context, id string) (*memories.Proposal, error) {
	row, err := r.q.GetMemoryProposal(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get memory proposal %s: %w", id, notFoundIfNoRows(err))
	}
	return toProposal(row), nil
}

func (r *MemoriesRepo) ListOpenProposals(ctx context.Context, projectID string, now time.Time) ([]*memories.Proposal, error) {
	rows, err := r.q.ListOpenMemoryProposals(ctx, sqlcgen.ListOpenMemoryProposalsParams{ProjectID: projectID, ExpiresAt: now.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list memory proposals for project %s: %w", projectID, err)
	}
	out := make([]*memories.Proposal, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProposal(row))
	}
	return out, nil
}

func (r *MemoriesRepo) AcceptProposal(ctx context.Context, id string, m *memories.Memory, decidedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := decideProposal(ctx, q, id, memories.ProposalAccepted, m.ID, m.CreatedBy, decidedAt); err != nil {
			return err
		}
		if err := insertMemory(ctx, q, m, ""); err != nil {
			return err
		}
		return enqueueMemoriesOutbox(ctx, tx, evts)
	})
}

func (r *MemoriesRepo) DismissProposal(ctx context.Context, id, decidedBy string, decidedAt time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := decideProposal(ctx, r.q.WithTx(tx), id, memories.ProposalDismissed, "", decidedBy, decidedAt); err != nil {
			return err
		}
		return enqueueMemoriesOutbox(ctx, tx, evts)
	})
}

// decideProposal closes a proposal still open at decidedAt; a second decision, or one past expiry, changes no row.
func decideProposal(ctx context.Context, q *sqlcgen.Queries, id, state, memoryID, decidedBy string, decidedAt time.Time) error {
	n, err := q.DecideMemoryProposal(ctx, sqlcgen.DecideMemoryProposalParams{
		State: state, MemoryID: memoryID, DecidedBy: decidedBy, DecidedAt: sql.NullInt64{Int64: decidedAt.Unix(), Valid: true},
		ID: id, ExpiresAt: decidedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("decide memory proposal %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("memory proposal %s is no longer open: %w", id, apperrs.ErrConflict)
	}
	return nil
}

func toProposal(row sqlcgen.MemoryProposal) *memories.Proposal {
	p := &memories.Proposal{
		ID: row.ID, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, TicketID: row.TicketID, TicketKey: row.TicketKey,
		Title: row.Title, WhenToUse: row.WhenToUse, Body: row.Body, Evidence: row.Evidence, State: row.State,
		MemoryID: row.MemoryID, ProposedBy: row.ProposedBy, ProposedVia: row.ProposedVia,
		ProposedAt: time.Unix(row.ProposedAt, 0).UTC(), ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC(), DecidedBy: row.DecidedBy,
	}
	if row.DecidedAt.Valid {
		at := time.Unix(row.DecidedAt.Int64, 0).UTC()
		p.DecidedAt = &at
	}
	return p
}
