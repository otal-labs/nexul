package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// chainAudit sets row's place on the chain and its hash, after the chain's last row or the purge's checkpoint.
func chainAudit(ctx context.Context, q *sqlcgen.Queries, row *sqlcgen.AppendAuditParams) error {
	heads, err := q.AuditChainHead(ctx)
	if err != nil {
		return fmt.Errorf("read the audit chain's head: %w", err)
	}
	prev, seq := integrations.AuditChainGenesis, int64(1)
	if len(heads) > 0 {
		prev, seq = heads[0].Hash.String, heads[0].Seq.Int64+1
	}
	row.ChainSeq = sql.NullInt64{Int64: seq, Valid: true}
	row.ChainVersion = sql.NullInt64{Int64: integrations.AuditChainVersion, Valid: true}
	hash, err := integrations.ChainHash(prev, integrations.ChainRow{
		Seq: seq, Version: integrations.AuditChainVersion, ID: row.ID, ActorType: row.ActorType, ActorID: row.ActorID,
		TokenID: nullable(row.TokenID), Action: row.Action, CreatedAt: row.CreatedAt, ComputerID: row.ComputerID,
		ComputerOwnerID: row.ComputerOwnerID, JobID: row.JobID, Via: nullable(row.Via), ViaComputerID: nullable(row.ViaComputerID),
		ViaTrailID: nullable(row.ViaTrailID),
	})
	if err != nil {
		return fmt.Errorf("hash audit row %s: %w", row.ID, err)
	}
	row.ChainHash = sql.NullString{String: hash, Valid: true}
	return nil
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

func toChainRow(row sqlcgen.AuditLog) integrations.ChainRow {
	return integrations.ChainRow{
		Seq: row.ChainSeq.Int64, Version: int(row.ChainVersion.Int64), Hash: row.ChainHash.String, ID: row.ID,
		ActorType: row.ActorType, ActorID: row.ActorID, TokenID: nullable(row.TokenID), Action: row.Action,
		CreatedAt: row.CreatedAt, ComputerID: row.ComputerID, ComputerOwnerID: row.ComputerOwnerID, JobID: row.JobID,
		Via: nullable(row.Via), ViaComputerID: nullable(row.ViaComputerID), ViaTrailID: nullable(row.ViaTrailID),
	}
}

// AuditChainCheckpoint returns the last row the purge took off the chain's start, or nil before it took any.
func (r *AuditRepo) AuditChainCheckpoint(ctx context.Context) (*integrations.ChainLink, error) {
	return chainCheckpoint(ctx, r.q)
}

func chainCheckpoint(ctx context.Context, q *sqlcgen.Queries) (*integrations.ChainLink, error) {
	rows, err := q.AuditChainCheckpoint(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the audit chain's checkpoint: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &integrations.ChainLink{Seq: rows[0].Seq, Hash: rows[0].Hash, CreatedAt: time.Unix(rows[0].CreatedAt, 0).UTC()}, nil
}

// AuditChainPage returns up to limit chained rows from fromSeq on, in chain order.
func (r *AuditRepo) AuditChainPage(ctx context.Context, fromSeq int64, limit int) ([]integrations.ChainRow, error) {
	return chainPage(ctx, r.q, fromSeq, limit)
}

func chainPage(ctx context.Context, q *sqlcgen.Queries, fromSeq int64, limit int) ([]integrations.ChainRow, error) {
	rows, err := q.AuditChainPage(ctx, sqlcgen.AuditChainPageParams{FromSeq: sql.NullInt64{Int64: fromSeq, Valid: true}, MaxRows: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read audit chain from %d: %w", fromSeq, err)
	}
	out := make([]integrations.ChainRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, toChainRow(row))
	}
	return out, nil
}

// CountUnchainedAudit counts the audit rows written before the chain began.
func (r *AuditRepo) CountUnchainedAudit(ctx context.Context) (int64, error) {
	n, err := r.q.CountUnchainedAudit(ctx)
	if err != nil {
		return 0, fmt.Errorf("count unchained audit rows: %w", err)
	}
	return n, nil
}

// ReadAuditChain hands start the checkpoint and the unchained count, then page each page of the chain in order, all
// read in one transaction, so a purge running meanwhile cannot leave a gap in what it hands over; readers never block
// the writer under WAL.
func (r *AuditRepo) ReadAuditChain(ctx context.Context, start func(*integrations.ChainLink, int64) error, page func([]integrations.ChainRow) error) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin audit chain read: %w", err)
	}
	defer func() {
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	q := r.q.WithTx(tx)
	cp, err := chainCheckpoint(ctx, q)
	if err != nil {
		return err
	}
	unchained, err := q.CountUnchainedAudit(ctx)
	if err != nil {
		return fmt.Errorf("count unchained audit rows: %w", err)
	}
	if err := start(cp, unchained); err != nil {
		return err
	}
	const size = 1000
	for from := int64(0); ; {
		rows, err := chainPage(ctx, q, from, size)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := page(rows); err != nil {
				return err
			}
		}
		if len(rows) < size {
			return nil
		}
		from = rows[len(rows)-1].Seq + 1
	}
}

// pruneAuditChain deletes the chain's oldest rows created before before, at most limit, stopping at the first newer
// one so no gap opens, and keeps the last one deleted as the checkpoint the chain verifies forward from.
func pruneAuditChain(ctx context.Context, q *sqlcgen.Queries, before time.Time, limit int) (int64, error) {
	rows, err := q.AuditChainPrefix(ctx, int64(limit))
	if err != nil {
		return 0, fmt.Errorf("read the audit chain's start: %w", err)
	}
	k := 0
	for k < len(rows) && rows[k].CreatedAt < before.Unix() {
		k++
	}
	if k == 0 {
		return 0, nil
	}
	last := rows[k-1]
	n, err := q.DeleteAuditChainThrough(ctx, last.ChainSeq)
	if err != nil {
		return 0, fmt.Errorf("delete the audit chain through %d: %w", last.ChainSeq.Int64, err)
	}
	err = q.SaveAuditChainCheckpoint(ctx, sqlcgen.SaveAuditChainCheckpointParams{Seq: last.ChainSeq.Int64, Hash: last.ChainHash.String, CreatedAt: last.CreatedAt})
	if err != nil {
		return 0, fmt.Errorf("save the audit chain's checkpoint: %w", err)
	}
	return n, nil
}
