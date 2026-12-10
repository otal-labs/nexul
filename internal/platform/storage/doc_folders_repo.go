package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// mainFolderName is the default folder every project is created with.
const mainFolderName = "Main"

func (r *DocsRepo) ListFolders(ctx context.Context, projectID string) ([]*docs.Folder, error) {
	rows, err := r.q.ListDocFoldersByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list folders for project %s: %w", projectID, err)
	}
	out := make([]*docs.Folder, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFolder(row))
	}
	return out, nil
}

func (r *DocsRepo) GetFolder(ctx context.Context, id string) (*docs.Folder, error) {
	row, err := r.q.GetDocFolder(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toFolder(row), nil
}

func (r *DocsRepo) DefaultFolder(ctx context.Context, projectID string) (*docs.Folder, error) {
	row, err := r.q.GetDefaultDocFolder(ctx, projectID)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toFolder(row), nil
}

func (r *DocsRepo) CreateFolder(ctx context.Context, f *docs.Folder, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := placeFolder(ctx, q, f); err != nil {
			return err
		}
		if err := insertDocFolder(ctx, q, f); err != nil {
			return err
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) FolderSubtree(ctx context.Context, id string) ([]string, error) {
	ids, err := r.q.ListDocFolderSubtree(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("folders inside %s: %w", id, err)
	}
	return ids, nil
}

// UpdateFolder checks the new parent inside the write, so two crossing moves can't make a loop.
func (r *DocsRepo) UpdateFolder(ctx context.Context, f *docs.Folder, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := placeFolder(ctx, q, f); err != nil {
			return err
		}
		n, err := q.UpdateDocFolder(ctx, sqlcgen.UpdateDocFolderParams{Name: f.Name, ParentID: f.ParentID, ReviewRequired: int64(boolInt(f.ReviewRequired)), UpdatedAt: f.UpdatedAt.Unix(), ID: f.ID})
		if err != nil {
			return fmt.Errorf("update folder %s: %w", f.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("update folder %s: %w", f.ID, apperrs.ErrNotFound)
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

func (r *DocsRepo) DeleteFolder(ctx context.Context, id, toFolderID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		subtree, err := q.ListDocFolderSubtree(ctx, id)
		if err != nil {
			return fmt.Errorf("folders inside %s: %w", id, err)
		}
		gone := idsJSON(subtree)
		if err := q.MoveDocsToFolder(ctx, sqlcgen.MoveDocsToFolderParams{ToFolderID: toFolderID, FromFolderIds: gone}); err != nil {
			return fmt.Errorf("move docs out of folder %s: %w", id, err)
		}
		n, err := q.DeleteDocFolders(ctx, gone)
		if err != nil {
			return fmt.Errorf("delete folder %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("delete folder %s: %w", id, apperrs.ErrNotFound)
		}
		if err := q.DeleteDocFolderRules(ctx, gone); err != nil {
			return fmt.Errorf("delete the rules of folder %s: %w", id, err)
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

// SetDocFolder moves a doc without bumping its version or its updated time: a move is not an edit.
func (r *DocsRepo) SetDocFolder(ctx context.Context, docID, folderID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDocFolder(ctx, sqlcgen.SetDocFolderParams{FolderID: folderID, ID: docID})
		if err != nil {
			return fmt.Errorf("move doc %s: %w", docID, err)
		}
		if n == 0 {
			return fmt.Errorf("move doc %s: %w", docID, apperrs.ErrNotFound)
		}
		return enqueueDocsOutbox(ctx, tx, evts)
	})
}

// placeFolder refuses a parent that is gone, in another project, or inside f, and a place that nests f's subtree deeper
// than docs.MaxFolderDepth; it reads inside the write, so a parent deleted meanwhile is caught.
func placeFolder(ctx context.Context, q *sqlcgen.Queries, f *docs.Folder) error {
	if f.ParentID == "" {
		return nil
	}
	chain, err := q.ListDocFolderChain(ctx, f.ParentID)
	if err != nil {
		return fmt.Errorf("folders around %s: %w", f.ParentID, err)
	}
	if len(chain) == 0 || chain[0].ProjectID != f.ProjectID {
		return fmt.Errorf("%w: folder %s is not a folder of this project", apperrs.ErrInvalid, f.ParentID)
	}
	if slices.ContainsFunc(chain, func(row sqlcgen.ListDocFolderChainRow) bool { return row.ID == f.ID }) {
		return fmt.Errorf("%w: a folder can't go inside itself or a folder within it", apperrs.ErrInvalid)
	}
	height, err := q.GetDocFolderSubtreeHeight(ctx, f.ID)
	if err != nil {
		return fmt.Errorf("folders inside %s: %w", f.ID, err)
	}
	if len(chain)+1+int(height) > docs.MaxFolderDepth {
		return fmt.Errorf("%w: folders nest at most %d deep", apperrs.ErrInvalid, docs.MaxFolderDepth)
	}
	return nil
}

func insertDocFolder(ctx context.Context, q *sqlcgen.Queries, f *docs.Folder) error {
	err := q.CreateDocFolder(ctx, sqlcgen.CreateDocFolderParams{
		ID: f.ID, ProjectID: f.ProjectID, ParentID: f.ParentID, Name: f.Name, IsDefault: int64(boolInt(f.IsDefault)),
		CreatedAt: f.CreatedAt.Unix(), UpdatedAt: f.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert folder %s: %w", f.Name, classifyWriteErr(err))
	}
	return nil
}

func toFolder(row sqlcgen.DocFolder) *docs.Folder {
	return &docs.Folder{
		ID: row.ID, ProjectID: row.ProjectID, ParentID: row.ParentID, Name: row.Name, IsDefault: row.IsDefault != 0,
		ReviewRequired: row.ReviewRequired != 0, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}
