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
)

// TakeClaim sets the ticket's claim unless another live at now holds it (ADR 0260); the check and the write are one
// statement, so two claims racing for a free ticket never both land.
func (r *TicketsRepo) TakeClaim(ctx context.Context, id, claimID string, c tickets.Claim, now time.Time, evts ...eventbus.OutboxEvent) error {
	return r.claimWrite(ctx, id, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.TakeTicketClaim(ctx, sqlcgen.TakeTicketClaimParams{
			ClaimID: claimID, ClaimedBy: c.By, ClaimedUntil: nullUnixPtr(c.Until), ID: id, Now: sql.NullInt64{Int64: now.Unix(), Valid: true},
		})
	})
}

// RenewClaim moves the lease of the claim claimID names and by holds; anything else changes nothing.
func (r *TicketsRepo) RenewClaim(ctx context.Context, id, claimID, by string, until time.Time, evts ...eventbus.OutboxEvent) error {
	return r.claimWrite(ctx, id, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.RenewTicketClaim(ctx, sqlcgen.RenewTicketClaimParams{
			ClaimedUntil: sql.NullInt64{Int64: until.Unix(), Valid: true}, ID: id, ClaimID: claimID, ClaimedBy: by,
		})
	})
}

// claimWrite runs one conditional claim write with its events; no row written is apperrs.ErrConflict.
func (r *TicketsRepo) claimWrite(ctx context.Context, id string, evts []eventbus.OutboxEvent, write func(*sqlcgen.Queries) (int64, error)) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := write(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("claim ticket %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("claim ticket %s: %w", id, apperrs.ErrConflict)
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
}

// ReleaseClaim drops the ticket's claim, reporting false when it held none.
func (r *TicketsRepo) ReleaseClaim(ctx context.Context, id string, evts ...eventbus.OutboxEvent) (released bool, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).ReleaseTicketClaim(ctx, id)
		if err != nil {
			return fmt.Errorf("release claim on ticket %s: %w", id, err)
		}
		if released = n > 0; !released {
			return nil
		}
		return enqueueTicketsOutbox(ctx, tx, evts)
	})
	return released, err
}

// LapseClaims ends every claim due by now and writes lapsed's events for those tickets, in one transaction of a fixed
// number of statements however many lapse.
func (r *TicketsRepo) LapseClaims(ctx context.Context, now time.Time, lapsed func([]*tickets.Ticket) []eventbus.OutboxEvent) (n int, err error) {
	due := sql.NullInt64{Int64: now.Unix(), Valid: true}
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		ids, err := q.ListLapsingTicketClaims(ctx, due)
		if err != nil || len(ids) == 0 {
			return err
		}
		if err := q.LapseTicketClaims(ctx, due); err != nil {
			return fmt.Errorf("lapse claims: %w", err)
		}
		rows, err := q.ListTicketsByIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("read lapsed tickets: %w", err)
		}
		labels, err := q.ListTicketLabelsForTickets(ctx, ids)
		if err != nil {
			return fmt.Errorf("read lapsed tickets' labels: %w", err)
		}
		n = len(ids)
		// These are the stored rows already, so nothing is read again for each.
		return insertOutboxRows(ctx, tx, lapsed(withLabels(toTickets(rows), labels)))
	})
	return n, err
}

// NextClaimDeadline is when the next live claim lapses; ok is false when none is live.
func (r *TicketsRepo) NextClaimDeadline(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.NextTicketClaimDeadline(ctx)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next claim deadline: %w", err)
	}
	at, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(at, 0).UTC(), true, nil
}
