package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ gitprovider.HostQueue = (*GitHostDeliveriesRepo)(nil)

// GitHostDeliveriesRepo stores the deliveries that wait for their connected git host to be asked about them.
type GitHostDeliveriesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Add queues a delivery, once however often its event comes.
func (r *GitHostDeliveriesRepo) Add(ctx context.Context, d gitprovider.HostDelivery) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).AddGitHostDelivery(ctx, sqlcgen.AddGitHostDeliveryParams{EventID: d.EventID, Host: d.Host, RepoID: d.RepoID, NextAttemptAt: d.NextAttempt.UnixMilli()})
		if err != nil {
			return fmt.Errorf("queue git host delivery %s: %w", d.EventID, classifyWriteErr(err))
		}
		return nil
	})
}

// BranchWaits reports whether a push or a deleted branch of the repository is queued.
func (r *GitHostDeliveriesRepo) BranchWaits(ctx context.Context, host string, repoID int64) (bool, error) {
	waits, err := r.q.GitHostBranchWaits(ctx, sqlcgen.GitHostBranchWaitsParams{Host: host, RepoID: repoID})
	if err != nil {
		return false, fmt.Errorf("look for a queued push of repository %d on %s: %w", repoID, host, err)
	}
	return waits, nil
}

// Next is one delivery per host with any, due or not.
func (r *GitHostDeliveriesRepo) Next(ctx context.Context) ([]gitprovider.HostDelivery, error) {
	rows, err := r.q.ListGitHostDeliveries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list git host deliveries: %w", err)
	}
	out := make([]gitprovider.HostDelivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, gitprovider.HostDelivery{EventID: row.EventID, Host: row.Host, RepoID: row.RepoID, Attempts: int(row.Attempts), NextAttempt: time.UnixMilli(row.NextAttemptAt)})
	}
	return out, nil
}

// Payload reads the queued event from the event log, ErrNotFound once the log has dropped it.
func (r *GitHostDeliveriesRepo) Payload(ctx context.Context, eventID string) ([]byte, error) {
	row, err := r.q.GetOutboxEvent(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("read git host delivery %s: %w", eventID, notFoundIfNoRows(err))
	}
	return row.Payload, nil
}

// Postpone keeps a delivery that failed for another attempt.
func (r *GitHostDeliveriesRepo) Postpone(ctx context.Context, d gitprovider.HostDelivery) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).PostponeGitHostDelivery(ctx, sqlcgen.PostponeGitHostDeliveryParams{Attempts: int64(d.Attempts), NextAttemptAt: d.NextAttempt.UnixMilli(), EventID: d.EventID})
		if err != nil {
			return fmt.Errorf("postpone git host delivery %s: %w", d.EventID, err)
		}
		return nil
	})
}

// Finish takes a delivery out of the queue, into the failed events when it was given up on.
func (r *GitHostDeliveriesRepo) Finish(ctx context.Context, eventID string, failed *deadletter.DeadLetter) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if failed != nil {
			err := q.PutDeadLetter(ctx, sqlcgen.PutDeadLetterParams{ID: failed.ID, Topic: failed.Topic, Payload: failed.Payload, Error: failed.Error, Attempts: int64(failed.Attempts)})
			if err != nil {
				return fmt.Errorf("put dead letter %s: %w", failed.ID, classifyWriteErr(err))
			}
		}
		if err := q.DeleteGitHostDelivery(ctx, eventID); err != nil {
			return fmt.Errorf("finish git host delivery %s: %w", eventID, err)
		}
		return nil
	})
}
