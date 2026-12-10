package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

func (r *DocsRepo) CreateShareLink(ctx context.Context, l *docs.ShareLink, tokenHash []byte, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertDocShareLink(ctx, sqlcgen.InsertDocShareLinkParams{
			ID: l.ID, DocID: l.DocID, TokenHash: tokenHash, CreatedBy: l.CreatedBy, CreatedAt: l.CreatedAt.Unix(), ExpiresAt: l.ExpiresAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert share link of doc %s: %w", l.DocID, classifyWriteErr(err))
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) ShareLinks(ctx context.Context, docID string, now time.Time, limit int) ([]*docs.ShareLink, error) {
	rows, err := r.q.ListLiveDocShareLinks(ctx, sqlcgen.ListLiveDocShareLinksParams{DocID: docID, ExpiresAt: now.Unix(), Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list share links of doc %s: %w", docID, err)
	}
	out := make([]*docs.ShareLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.ShareLink{
			ID: row.ID, DocID: row.DocID, CreatedBy: row.CreatedBy, LastUsedOn: row.LastUsedOn,
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC(),
		})
	}
	return out, nil
}

func (r *DocsRepo) DeleteShareLink(ctx context.Context, docID, id string, evts ...eventbus.OutboxEvent) (bool, error) {
	var found bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteDocShareLink(ctx, sqlcgen.DeleteDocShareLinkParams{ID: id, DocID: docID})
		if err != nil {
			return fmt.Errorf("delete share link %s: %w", id, err)
		}
		if found = n > 0; !found {
			return nil
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
	return found, err
}

func (r *DocsRepo) SharedDoc(ctx context.Context, tokenHash []byte, now time.Time) (*docs.SharedDoc, error) {
	row, err := r.q.GetSharedDoc(ctx, sqlcgen.GetSharedDocParams{TokenHash: tokenHash, ExpiresAt: now.Unix()})
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return &docs.SharedDoc{LinkID: row.LinkID, LastUsedOn: row.LastUsedOn, Doc: &docs.Doc{
		ID: row.ID, Title: row.Title, FolderID: row.FolderID, Version: int(row.Version), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}}, nil
}

func (r *DocsRepo) TouchShareLink(ctx context.Context, id, day string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).TouchDocShareLink(ctx, sqlcgen.TouchDocShareLinkParams{Day: day, ID: id}); err != nil {
			return fmt.Errorf("stamp share link %s: %w", id, err)
		}
		return nil
	})
}
