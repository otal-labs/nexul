package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/collab"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ collab.Store = (*CollabRepo)(nil)

// CollabRepo persists the opaque Y.js update log and the per-doc session watermark.
type CollabRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// AppendUpdate stores one payload and returns its seq. The snapshot and increment kinds share one per-doc counter, so
// replay ordering is total; a snapshot replaces the older snapshots and the increments at or below baseSeq, unless
// baseSeq is below the stored snapshot's seq (collab.ErrSnapshotBehind). The seq is above the doc's session seq too,
// which a reset raises past every row (NEXUL-511).
func (r *CollabRepo) AppendUpdate(ctx context.Context, docID, actorID string, kind collab.UpdateKind, payload string, baseSeq int64) (int64, error) {
	now := time.Now().Unix()
	var seq int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if kind == collab.KindSnapshot {
			stored, err := q.GetLatestCollabSnapshotSeq(ctx, docID)
			if err != nil {
				return fmt.Errorf("load snapshot seq for doc %s: %w", docID, err)
			}
			if baseSeq < stored {
				return fmt.Errorf("snapshot of doc %s based at %d, below %d: %w", docID, baseSeq, stored, collab.ErrSnapshotBehind)
			}
		}
		var err error
		seq, err = q.AppendCollabUpdate(ctx, sqlcgen.AppendCollabUpdateParams{
			DocID: docID, Kind: string(kind), ActorID: actorID, Payload: payload, CreatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("append %s update for doc %s: %w", kind, docID, classifyWriteErr(err))
		}
		err = q.TouchCollabSession(ctx, sqlcgen.TouchCollabSessionParams{DocID: docID, LastSeq: seq, LastCommitAt: now})
		if err != nil {
			return fmt.Errorf("touch collab session %s: %w", docID, err)
		}
		if kind != collab.KindSnapshot {
			return nil
		}
		// An increment above baseSeq may be missing from the snapshot, so it stays for the replay.
		err = q.DeleteCollabUpdatesASnapshotHolds(ctx, sqlcgen.DeleteCollabUpdatesASnapshotHoldsParams{DocID: docID, SnapshotSeq: seq, BaseSeq: baseSeq})
		if err != nil {
			return fmt.Errorf("drop what snapshot %d of doc %s replaces: %w", seq, docID, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return seq, nil
}

// LoadReplay returns the newest snapshot plus every stored increment, which a snapshot keeps only when it may not hold
// them, and the current seq (the joining client's baseline for its first commit).
func (r *CollabRepo) LoadReplay(ctx context.Context, docID string) (collab.Replay, error) {
	var replay collab.Replay
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Newest snapshot first: the replay only needs the latest one.
		snap, err := q.GetLatestCollabSnapshot(ctx, docID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("load snapshot for doc %s: %w", docID, err)
		}
		if err == nil {
			replay.Snapshot = toStoredUpdate(snap)
		}
		rows, err := q.ListCollabIncrements(ctx, docID)
		if err != nil {
			return fmt.Errorf("load increments for doc %s: %w", docID, err)
		}
		for _, row := range rows {
			replay.Increments = append(replay.Increments, *toStoredUpdate(row))
		}
		seq, err := q.GetCollabSessionSeq(ctx, docID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("load session seq for doc %s: %w", docID, err)
		}
		replay.Seq = seq
		return nil
	})
	if err != nil {
		return collab.Replay{}, err
	}
	return replay, nil
}

func toStoredUpdate(row sqlcgen.CollabUpdate) *collab.StoredUpdate {
	return &collab.StoredUpdate{
		Seq:       row.Seq,
		Kind:      collab.UpdateKind(row.Kind),
		ActorID:   row.ActorID,
		Payload:   row.Payload,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}

// Reset deletes a doc's whole update log and raises its session seq past every stored seq, where the next append
// starts.
func (r *CollabRepo) Reset(ctx context.Context, docID string) (int64, error) {
	var seq int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Bumped before the delete, so the seq is above the doc's rows even where an older build left last_seq below them.
		var err error
		seq, err = q.BumpCollabSessionSeq(ctx, sqlcgen.BumpCollabSessionSeqParams{DocID: docID, LastCommitAt: time.Now().Unix()})
		if err != nil {
			return fmt.Errorf("bump collab session %s: %w", docID, classifyWriteErr(err))
		}
		if err := q.DeleteCollabUpdates(ctx, docID); err != nil {
			return fmt.Errorf("delete updates for doc %s: %w", docID, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return seq, nil
}
