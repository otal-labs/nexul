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

// chainAudit sets row's place on the chain and its hash, after the chain's last row or the purge's checkpoint; on an
// error row is left unchanged.
func chainAudit(ctx context.Context, q *sqlcgen.Queries, row *sqlcgen.AppendAuditParams) error {
	heads, err := q.AuditChainHead(ctx)
	if err != nil {
		return fmt.Errorf("read the audit chain's head: %w", err)
	}
	prev, seq := integrations.AuditChainGenesis, int64(1)
	if len(heads) > 0 {
		prev, seq = heads[0].Hash.String, heads[0].Seq.Int64+1
	}
	hash, err := integrations.ChainHash(prev, integrations.ChainRow{
		Seq: seq, Version: integrations.AuditChainVersion, ID: row.ID, ActorType: row.ActorType, ActorID: row.ActorID,
		TokenID: nullable(row.TokenID), Action: row.Action, CreatedAt: row.CreatedAt, ComputerID: row.ComputerID,
		ComputerOwnerID: row.ComputerOwnerID, JobID: row.JobID, Via: nullable(row.Via), ViaComputerID: nullable(row.ViaComputerID),
		ViaTrailID: nullable(row.ViaTrailID),
	})
	if err != nil {
		return fmt.Errorf("hash audit row %s: %w", row.ID, err)
	}
	row.ChainSeq = sql.NullInt64{Int64: seq, Valid: true}
	row.ChainVersion = sql.NullInt64{Int64: integrations.AuditChainVersion, Valid: true}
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

// ReadAuditChain calls read with the chain as one read transaction sees it; a reader never blocks the writer under WAL.
func (r *AuditRepo) ReadAuditChain(ctx context.Context, read func(integrations.ChainSnapshot) error) (err error) {
	// ReadOnly begins deferred: the DSN's _txlock=immediate would make this read wait on every writer for the lock.
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin audit chain read: %w", err)
	}
	defer func() {
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	return read(chainSnapshot{ctx: ctx, q: r.q.WithTx(tx)})
}

type chainSnapshot struct {
	ctx context.Context
	q   *sqlcgen.Queries
}

func (s chainSnapshot) Checkpoint() (*integrations.ChainLink, error) {
	rows, err := s.q.AuditChainCheckpoint(s.ctx)
	if err != nil {
		return nil, fmt.Errorf("read the audit chain's checkpoint: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &integrations.ChainLink{Seq: rows[0].Seq, Hash: rows[0].Hash, CreatedAt: time.Unix(rows[0].CreatedAt, 0).UTC()}, nil
}

func (s chainSnapshot) Page(fromSeq int64, limit int) ([]integrations.ChainRow, error) {
	rows, err := s.q.AuditChainPage(s.ctx, sqlcgen.AuditChainPageParams{FromSeq: sql.NullInt64{Int64: fromSeq, Valid: true}, MaxRows: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read audit chain from %d: %w", fromSeq, err)
	}
	out := make([]integrations.ChainRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, toChainRow(row))
	}
	return out, nil
}

func (s chainSnapshot) Unchained() (int64, error) {
	n, err := s.q.CountUnchainedAudit(s.ctx)
	if err != nil {
		return 0, fmt.Errorf("count unchained audit rows: %w", err)
	}
	return n, nil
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
