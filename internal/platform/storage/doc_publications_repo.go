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

func (r *DocsRepo) Publications(ctx context.Context, projectID string) (map[string]*docs.Publication, error) {
	rows, err := r.q.ListDocPublicationsByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list publications of project %s: %w", projectID, err)
	}
	out := make(map[string]*docs.Publication, len(rows))
	for _, row := range rows {
		out[row.FolderID] = toPublication(row)
	}
	return out, nil
}

func (r *DocsRepo) PublicationBySite(ctx context.Context, site string) (*docs.Publication, error) {
	row, err := r.q.GetDocPublicationBySite(ctx, site)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	p := toPublication(sqlcgen.DocPublication{FolderID: row.FolderID, Site: row.Site, Indexable: row.Indexable, PublishedBy: row.PublishedBy, PublishedAt: row.PublishedAt})
	p.FolderName = row.FolderName
	return p, nil
}

func (r *DocsRepo) SavePublication(ctx context.Context, p *docs.Publication, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertDocPublication(ctx, sqlcgen.UpsertDocPublicationParams{
			FolderID: p.FolderID, Site: p.Site, Indexable: boolToInt(p.Indexable), PublishedBy: p.PublishedBy, PublishedAt: p.PublishedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save publication of folder %s: %w", p.FolderID, classifyWriteErr(err))
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) DeletePublication(ctx context.Context, folderID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := r.q.WithTx(tx).DeleteDocPublication(ctx, folderID); err != nil {
			return fmt.Errorf("delete publication of folder %s: %w", folderID, err)
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) PublishedDocs(ctx context.Context, folderID string, limit int) ([]*docs.Doc, error) {
	rows, err := r.q.ListPublishedDocs(ctx, sqlcgen.ListPublishedDocsParams{FolderID: folderID, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list published docs of folder %s: %w", folderID, err)
	}
	out := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.Doc{ID: row.ID, FolderID: folderID, Title: row.Title, Version: int(row.Version), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()})
	}
	return out, nil
}

func toPublication(row sqlcgen.DocPublication) *docs.Publication {
	return &docs.Publication{
		FolderID: row.FolderID, Site: row.Site, Indexable: row.Indexable != 0,
		PublishedBy: row.PublishedBy, PublishedAt: time.Unix(row.PublishedAt, 0).UTC(),
	}
}

// PublishedBodies returns the bodies of the docs among ids that are unarchived in the folder.
func (r *DocsRepo) PublishedBodies(ctx context.Context, folderID string, ids []string) ([]*docs.Doc, error) {
	if len(ids) == 0 {
		return []*docs.Doc{}, nil
	}
	rows, err := r.q.ListPublishedBodies(ctx, sqlcgen.ListPublishedBodiesParams{FolderID: folderID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("published bodies of folder %s: %w", folderID, err)
	}
	out := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.Doc{ID: row.ID, FolderID: folderID, Body: row.Body})
	}
	return out, nil
}

func (r *DocsRepo) DocIsPublic(ctx context.Context, docID string, now time.Time) (bool, error) {
	public, err := r.q.DocIsPublic(ctx, sqlcgen.DocIsPublicParams{DocID: docID, Now: now.Unix()})
	if err != nil {
		return false, fmt.Errorf("is doc %s public: %w", docID, err)
	}
	return public != 0, nil
}
