package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

func (r *DocsRepo) InsertChangeRequest(ctx context.Context, c *docs.ChangeRequest, maxOpen, maxByProposer int, evts ...eventbus.OutboxEvent) error {
	edits, err := json.Marshal(c.Edits)
	if err != nil {
		return fmt.Errorf("encode change request %s: %w", c.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		open, err := q.CountOpenDocChangeRequests(ctx, c.DocID)
		if err != nil {
			return fmt.Errorf("count change requests of doc %s: %w", c.DocID, err)
		}
		if open >= int64(maxOpen) {
			return docs.ErrChangeCap
		}
		mine, err := q.CountOpenDocChangeRequestsByProposer(ctx, sqlcgen.CountOpenDocChangeRequestsByProposerParams{ProposedBy: c.ProposedBy, DocID: c.DocID})
		if err != nil {
			return fmt.Errorf("count open change requests of %s: %w", c.ProposedBy, err)
		}
		if mine >= int64(maxByProposer) {
			return docs.ErrProposerCap
		}
		err = q.InsertDocChangeRequest(ctx, sqlcgen.InsertDocChangeRequestParams{
			ID: c.ID, DocID: c.DocID, Edits: string(edits), BaseVersion: int64(c.BaseVersion),
			ProposedBy: c.ProposedBy, ProposedVia: c.ProposedVia, ProposedAt: c.ProposedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert change request %s: %w", c.ID, classifyWriteErr(err))
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) GetChangeRequest(ctx context.Context, id string) (*docs.ChangeRequest, error) {
	row, err := r.q.GetDocChangeRequest(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get change request %s: %w", id, notFoundIfNoRows(err))
	}
	return toChangeRequest(row)
}

func (r *DocsRepo) ListOpenChangeRequests(ctx context.Context, docID string) ([]*docs.ChangeRequest, error) {
	rows, err := r.q.ListOpenDocChangeRequests(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list change requests of doc %s: %w", docID, err)
	}
	out := make([]*docs.ChangeRequest, 0, len(rows))
	for _, row := range rows {
		c, err := toChangeRequest(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *DocsRepo) CountOpenChangeRequests(ctx context.Context, docID string) (int, error) {
	n, err := r.q.CountOpenDocChangeRequests(ctx, docID)
	if err != nil {
		return 0, fmt.Errorf("count change requests of doc %s: %w", docID, err)
	}
	return int(n), nil
}

func (r *DocsRepo) DeclineChangeRequest(ctx context.Context, id, decidedBy string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := decideChange(ctx, r.q.WithTx(tx), id, docs.ChangeDeclined, decidedBy, at, sql.NullInt64{}); err != nil {
			return err
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

// acceptChange decides the change request a save applies, inside the save: the doc must still be at the version its
// edits were checked against, so a save that landed between the check and this write refuses the accept.
func acceptChange(ctx context.Context, q *sqlcgen.Queries, d *docs.Doc, current int) error {
	a := d.Accepting
	if a == nil {
		return nil
	}
	if current != a.AtVersion {
		return fmt.Errorf("doc %s changed while accepting change request %s; reload and try again: %w", d.ID, a.RequestID, apperrs.ErrConflict)
	}
	return decideChange(ctx, q, a.RequestID, docs.ChangeAccepted, a.DecidedBy, a.DecidedAt, sql.NullInt64{Int64: int64(d.Version), Valid: true})
}

// decideChange closes a change request still open; a second decision changes no row.
func decideChange(ctx context.Context, q *sqlcgen.Queries, id, state, decidedBy string, at time.Time, version sql.NullInt64) error {
	n, err := q.DecideDocChangeRequest(ctx, sqlcgen.DecideDocChangeRequestParams{
		State: state, DecidedBy: decidedBy, DecidedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, Version: version, ID: id,
	})
	if err != nil {
		return fmt.Errorf("decide change request %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("change request %s is no longer open: %w", id, apperrs.ErrConflict)
	}
	return nil
}

func toChangeRequest(row sqlcgen.DocChangeRequest) (*docs.ChangeRequest, error) {
	var edits []textedit.Edit
	if err := json.Unmarshal([]byte(row.Edits), &edits); err != nil {
		return nil, fmt.Errorf("decode change request %s: %w", row.ID, err)
	}
	c := &docs.ChangeRequest{
		ID: row.ID, DocID: row.DocID, Edits: edits, BaseVersion: int(row.BaseVersion), State: row.State,
		ProposedBy: row.ProposedBy, ProposedVia: row.ProposedVia, ProposedAt: time.Unix(row.ProposedAt, 0).UTC(),
		DecidedBy: row.DecidedBy, Version: int(row.Version.Int64),
	}
	if row.DecidedAt.Valid {
		at := time.Unix(row.DecidedAt.Int64, 0).UTC()
		c.DecidedAt = &at
	}
	return c, nil
}
