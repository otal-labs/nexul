package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/searchindex"
)

var _ docs.Repo = (*DocsRepo)(nil)

type DocsRepo struct {
	db    *sql.DB
	w     *Serializer
	q     *sqlcgen.Queries
	scans vectorScans
}

func (r *DocsRepo) Create(ctx context.Context, d *docs.Doc, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if d.FolderID != "" {
			if err := folderStands(ctx, q, d.FolderID); err != nil {
				return err
			}
		}
		err := q.CreateDoc(ctx, sqlcgen.CreateDocParams{
			ID:        d.ID,
			ProjectID: sql.NullString{String: d.ProjectID, Valid: d.ProjectID != ""},
			FolderID:  d.FolderID,
			Title:     d.Title,
			Body:      d.Body,
			BodyMd:    richtext.ToMarkdown(d.Body),
			Snippet:   docSnippet(d.Body),
			Version:   int64(d.Version),
			Archived:  boolToInt(d.Archived),
			CreatedBy: d.CreatedBy,
			CreatedAt: d.CreatedAt.Unix(),
			UpdatedAt: d.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert doc %s: %w", d.ID, classifyWriteErr(err))
		}
		if err := insertDocVersion(ctx, q, d, soleEditor(d.CreatedBy), d.Via); err != nil {
			return err
		}
		if err := addAutoWatcher(ctx, q, d.ID, d.CreatedBy, d.CreatedAt); err != nil {
			return err
		}
		if err := openSettle(ctx, q, d, true); err != nil {
			return err
		}
		if len(d.CreatorHolds) > 0 {
			_, err := q.UpsertOverwrite(ctx, sqlcgen.UpsertOverwriteParams{
				ResourceType: "doc", ResourceID: d.ID, UserID: nullString(d.CreatedBy), Allow: setJSON(permissions.Set(d.CreatorHolds)), Deny: setJSON(nil), Now: d.CreatedAt.Unix(),
			})
			if err != nil {
				return fmt.Errorf("give %s their rights on doc %s: %w", d.CreatedBy, d.ID, classifyWriteErr(err))
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// ListHeads reads many docs in one statement with only what a search hit shows, never the body. A missing id is left out.
func (r *DocsRepo) ListHeads(ctx context.Context, ids []string) ([]*docs.Doc, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListDocHeadsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list docs by id: %w", err)
	}
	out := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.Doc{ID: row.ID, Title: row.Title, ProjectID: row.ProjectID, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()})
	}
	return out, nil
}

func (r *DocsRepo) GetByID(ctx context.Context, id string) (*docs.Doc, error) {
	row, err := r.q.GetDoc(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toDoc(row), nil
}

// Locked is whether the doc refuses edits, read without its text.
func (r *DocsRepo) Locked(ctx context.Context, id string) (bool, error) {
	locked, err := r.q.IsDocLocked(ctx, id)
	return locked != 0, notFoundIfNoRows(err)
}

// ScopesOf returns the project and workspace of each known doc in ids, in one read; a doc in no project has neither.
func (r *DocsRepo) ScopesOf(ctx context.Context, ids []string) (map[string]access.DocScope, error) {
	out := make(map[string]access.DocScope, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListDocScopes(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("scopes of docs: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = access.DocScope{WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, FolderID: row.FolderID, Trashed: row.Trashed}
	}
	return out, nil
}

// FolderScope returns the project and workspace a folder lives in and the folders it sits inside, for access;
// ErrNotFound for an unknown folder.
func (r *DocsRepo) FolderScope(ctx context.Context, id string) (access.DocScope, error) {
	rows, err := r.q.ListDocFolderChain(ctx, id)
	if err != nil {
		return access.DocScope{}, fmt.Errorf("scope of folder %s: %w", id, err)
	}
	if len(rows) == 0 {
		return access.DocScope{}, fmt.Errorf("scope of folder %s: %w", id, apperrs.ErrNotFound)
	}
	scope := access.DocScope{WorkspaceID: rows[0].WorkspaceID, ProjectID: rows[0].ProjectID, FolderID: id, Folders: []string{}}
	for _, row := range rows {
		if row.Depth > 0 {
			scope.Folders = append(scope.Folders, row.ID)
		}
	}
	return scope, nil
}

func (r *DocsRepo) List(ctx context.Context) ([]*docs.Doc, error) {
	rows, err := r.q.ListDocs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list docs: %w", err)
	}
	return toDocs(rows), nil
}

// ListByProject returns the docs in a given project, oldest first.
func (r *DocsRepo) ListByProject(ctx context.Context, projectID string) ([]*docs.Doc, error) {
	rows, err := r.q.ListDocsByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("list docs for project %s: %w", projectID, err)
	}
	out := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		out = append(out, toListedDoc(sqlcgen.ListDocsByIDsRow(row)))
	}
	return out, nil
}

func (r *DocsRepo) IDsInProject(ctx context.Context, projectID string, ids []string) ([]string, error) {
	kept, err := r.q.ListDocIDsInProject(ctx, sqlcgen.ListDocIDsInProjectParams{ProjectID: nullString(projectID), Ids: idsJSON(ids)})
	if err != nil {
		return nil, fmt.Errorf("docs in project %s: %w", projectID, err)
	}
	return kept, nil
}

func (r *DocsRepo) Update(ctx context.Context, d *docs.Doc, editorID, via string, events docs.SavedEvents) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Two saves that read the same version would both claim the next one; numbering inside the write keeps both.
		cur, err := q.GetDoc(ctx, d.ID)
		if err != nil {
			return fmt.Errorf("update doc %s: %w", d.ID, notFoundIfNoRows(err))
		}
		if d.BasedOn != 0 && d.BasedOn != int(cur.Version) {
			return fmt.Errorf("doc %s changed while edits were applied to version %d: %w", d.ID, d.BasedOn, apperrs.ErrConflict)
		}
		if err := stillPrivate(ctx, q, d); err != nil {
			return err
		}
		keepStored(d, cur)
		version, err := q.UpdateDoc(ctx, sqlcgen.UpdateDocParams{
			Title: d.Title, Body: d.Body, BodyMd: richtext.ToMarkdown(d.Body), Snippet: docSnippet(d.Body),
			UpdatedAt: d.UpdatedAt.Unix(), ID: d.ID,
		})
		if err != nil {
			return fmt.Errorf("update doc %s: %w", d.ID, notFoundIfNoRows(err))
		}
		d.Version = int(version)
		// In the save's own transaction: a crash before the room's reset would otherwise leave its older text to be saved back.
		if !d.KeepBody {
			if err := q.DeleteCollabUpdates(ctx, d.ID); err != nil {
				return fmt.Errorf("drop the live updates of doc %s: %w", d.ID, err)
			}
		}
		if err := acceptChange(ctx, q, d, int(cur.Version)); err != nil {
			return err
		}
		editors, via := savedBy(d, editorID, via)
		if err := writeSaveVersion(ctx, q, d, editors, via); err != nil {
			return err
		}
		if err := addAutoWatcher(ctx, q, d.ID, editorID, d.UpdatedAt); err != nil {
			return err
		}
		if err := openSettle(ctx, q, d, false); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, events.Of(d))
	})
}

// stillPrivate refuses a save that must stay private once anyone can open the doc: a person may have published it since the
// save was prepared.
func stillPrivate(ctx context.Context, q *sqlcgen.Queries, d *docs.Doc) error {
	if !d.KeepPrivate {
		return nil
	}
	public, err := q.DocIsPublic(ctx, sqlcgen.DocIsPublicParams{DocID: d.ID, Now: d.UpdatedAt.Unix()})
	if err != nil {
		return fmt.Errorf("is doc %s public: %w", d.ID, err)
	}
	if public != 0 {
		return docs.ErrPublicDoc
	}
	return nil
}

// keepStored fills in what the save leaves alone from the stored row; a restore that then holds something else than its
// version did no longer names it.
func keepStored(d *docs.Doc, cur sqlcgen.Doc) {
	if d.KeepTitle && d.Title != cur.Title {
		d.Title, d.RestoredFrom = cur.Title, 0
	}
	if d.KeepBody && d.Body != cur.Body {
		d.Body, d.RestoredFrom = cur.Body, 0
	}
}

// savedBy credits an accepted change request's version to its proposer, through the way they proposed it, before the
// person who accepted it, so History never reads as if the accepter wrote the text.
func savedBy(d *docs.Doc, editorID, via string) ([]string, string) {
	a := d.Accepting
	if a == nil || a.ProposedBy == "" {
		return soleEditor(editorID), via
	}
	if a.ProposedBy == editorID {
		return soleEditor(editorID), a.ProposedVia
	}
	return []string{a.ProposedBy, editorID}, a.ProposedVia
}

// SetArchived flips a doc's archived flag without bumping its version.
func (r *DocsRepo) SetArchived(ctx context.Context, id string, archived bool, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDocArchived(ctx, sqlcgen.SetDocArchivedParams{
			Archived: boolToInt(archived), UpdatedAt: time.Now().Unix(), ID: id,
		})
		if err := affectedOne(n, err, "set archived %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SetLocked flips a doc's locked flag without bumping its version or its updated time.
func (r *DocsRepo) SetLocked(ctx context.Context, id string, locked bool, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDocLocked(ctx, sqlcgen.SetDocLockedParams{Locked: boolToInt(locked), ID: id})
		if err := affectedOne(n, err, "set locked %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// CommitBody writes converged state without a version row; FTS re-indexes on commit, not per keystroke.
func (r *DocsRepo) CommitBody(ctx context.Context, d *docs.Doc, editorID string, events docs.SavedEvents) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		stored, err := q.CommitDocBody(ctx, sqlcgen.CommitDocBodyParams{
			Title: sql.NullString{String: d.Title, Valid: !d.KeepTitle}, Body: d.Body, BodyMd: richtext.ToMarkdown(d.Body),
			Snippet: docSnippet(d.Body), UpdatedAt: d.UpdatedAt.Unix(), ID: d.ID,
		})
		if err != nil {
			return fmt.Errorf("commit body doc %s: %w", d.ID, notFoundIfNoRows(err))
		}
		d.Title, d.Version = stored.Title, int(stored.Version)
		if err := addAutoWatcher(ctx, q, d.ID, editorID, d.UpdatedAt); err != nil {
			return err
		}
		if err := openSettle(ctx, q, d, false); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, events.Of(d))
	})
}

// AppendSittingVersion writes the doc's current title and body as a version crediting editorIDs, unless the newest
// version already holds them; it reuses the doc's own version number, which flushes advance without a row.
func (r *DocsRepo) AppendSittingVersion(ctx context.Context, id string, editorIDs []string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetDoc(ctx, id)
		if err != nil {
			return fmt.Errorf("sitting version of doc %s: %w", id, notFoundIfNoRows(err))
		}
		d := toDoc(row)
		d.UpdatedAt = at
		return writeSaveVersion(ctx, q, d, editorIDs, "")
	})
}

// CreateNamedVersion snapshots the stored doc under v's name and author, on the number the doc's counter advances to.
func (r *DocsRepo) CreateNamedVersion(ctx context.Context, v *docs.DocVersion) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		stored, err := q.BumpDocVersion(ctx, v.DocID)
		if err != nil {
			return fmt.Errorf("bump doc %s version: %w", v.DocID, notFoundIfNoRows(err))
		}
		v.Title, v.Body, v.Version = stored.Title, stored.Body, int(stored.Version)
		size, err := docSizer(q, v.DocID).againstNewest(ctx, docVersionText(v.Title, v.Body))
		if err != nil {
			return fmt.Errorf("size named version %s v%d: %w", v.DocID, v.Version, err)
		}
		err = q.InsertNamedDocVersion(ctx, sqlcgen.InsertNamedDocVersionParams{
			DocID: v.DocID, Version: int64(v.Version), Title: v.Title, Body: v.Body,
			Name: v.Name, AuthorID: v.AuthorID, EditorIds: idsJSON(v.EditorIDs), Via: v.Via,
			WordsAdded: size.added, WordsRemoved: size.removed, CreatedAt: v.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert named version %s v%d: %w", v.DocID, v.Version, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *DocsRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return purgeDoc(ctx, tx, r.q.WithTx(tx), id, evts)
	})
}

// purgeDoc deletes a doc for good: its versions, thread, attachments and runbook links go by cascade, the tickets filed
// from it lose their source, and the rules on it, which have no FK to docs, are deleted with it.
func purgeDoc(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, id string, evts []eventbus.OutboxEvent) error {
	if err := q.ClearTicketsSourceDoc(ctx, sql.NullString{String: id, Valid: true}); err != nil {
		return fmt.Errorf("clear the source of tickets filed from doc %s: %w", id, err)
	}
	if err := q.DeleteOverwritesByResource(ctx, sqlcgen.DeleteOverwritesByResourceParams{ResourceType: "doc", ResourceID: id}); err != nil {
		return fmt.Errorf("delete the rules on doc %s: %w", id, err)
	}
	n, err := q.DeleteDoc(ctx, id)
	if err := affectedOne(n, classifyWriteErr(err), "delete doc %s", id); err != nil {
		return err
	}
	return insertOutboxRows(ctx, tx, evts)
}

func (r *DocsRepo) GetTrashed(ctx context.Context, id string) (*docs.Doc, error) {
	row, err := r.q.GetTrashedDoc(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toDoc(row), nil
}

func (r *DocsRepo) GetOrTrashed(ctx context.Context, id string) (*docs.Doc, error) {
	row, err := r.q.GetDocOrTrashed(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return toDoc(row), nil
}

func (r *DocsRepo) Trash(ctx context.Context, id, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).TrashDoc(ctx, sqlcgen.TrashDocParams{ID: id, DeletedBy: by, DeletedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}})
		if err := affectedOne(n, err, "trash doc %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DocsRepo) RestoreFromTrash(ctx context.Context, id, folderID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := folderStands(ctx, q, folderID); err != nil {
			return err
		}
		n, err := q.RestoreTrashedDoc(ctx, sqlcgen.RestoreTrashedDocParams{ID: id, FolderID: folderID})
		if err := affectedOne(n, err, "restore doc %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DocsRepo) ListVersions(ctx context.Context, docID string) ([]*docs.DocVersion, error) {
	rows, err := r.q.ListDocVersions(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list doc versions %s: %w", docID, err)
	}
	var out []*docs.DocVersion
	for _, row := range rows {
		out = append(out, &docs.DocVersion{
			DocID: row.DocID, Version: int(row.Version), Title: row.Title, Body: row.Body,
			Name: row.Name, AuthorID: row.AuthorID, EditorIDs: decodeJSON(row.EditorIds, []string{}), Via: row.Via,
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		})
	}
	return out, nil
}

func (r *DocsRepo) ListVersionSummaries(ctx context.Context, docID string) ([]docs.VersionSummary, error) {
	rows, err := r.q.ListDocVersionSummaries(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list doc version summaries %s: %w", docID, err)
	}
	out := make([]docs.VersionSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, docs.VersionSummary{
			Version: int(row.Version), CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), Name: row.Name,
			EditorIDs: decodeJSON(row.EditorIds, []string{}), Via: row.Via,
			WordsAdded: nullableInt(row.WordsAdded), WordsRemoved: nullableInt(row.WordsRemoved), RestoredFrom: nullableInt(row.RestoredFrom),
		})
	}
	return out, nil
}

func (r *DocsRepo) GetVersion(ctx context.Context, docID string, version int) (*docs.DocVersion, error) {
	row, err := r.q.GetDocVersion(ctx, sqlcgen.GetDocVersionParams{DocID: docID, Version: int64(version)})
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return &docs.DocVersion{
		DocID: row.DocID, Version: int(row.Version), Title: row.Title, Body: row.Body,
		Name: row.Name, AuthorID: row.AuthorID, EditorIDs: decodeJSON(row.EditorIds, []string{}), Via: row.Via,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}, nil
}

// Page reads one window of the docs f and scope keep, and how many they keep in all: oldest first, or by relevance when
// f.Query searches them, which an archived doc never matches.
func (r *DocsRepo) Page(ctx context.Context, f docs.DocFilter, scope docs.DocScope, w paging.Window) ([]*docs.Doc, int, error) {
	q := pageQuery{from: "docs d", id: "d.id", order: "d.created_at, d.id"}
	if f.Trash {
		q.order = "d.deleted_at DESC, d.id DESC"
	}
	if f.Query != "" {
		match := searchMatch(f.Query)
		q = pageQuery{id: "d.id", order: "h.tier, h.rank, d.id"}
		q.from, q.fromArgs = match.docHits()
		q.countFrom, q.countFromArgs = match.docMatches()
	}
	q.docsOf(f)
	q.docsIn(scope)
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page docs: %w", err)
	}
	if len(ids) == 0 {
		return []*docs.Doc{}, total, nil
	}
	rows, err := r.q.ListDocsByIDs(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("page docs: %w", err)
	}
	listed := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		listed = append(listed, toListedDoc(row))
	}
	return inOrder(ids, listed, func(d *docs.Doc) string { return d.ID }), total, nil
}

// CloseTo reads the ids of the docs f and scope keep that are nearest in meaning to near and hold none of f.Query's words.
func (r *DocsRepo) CloseTo(ctx context.Context, f docs.DocFilter, scope docs.DocScope, near *meaning.Query) ([]string, error) {
	q := pageQuery{}
	q.docsOf(f)
	q.docsIn(scope)
	q.where(inLiveWorkspace("d"))
	ids, err := r.scans.closest(ctx, r.db, searchindex.KindDoc, "docs", "d", q, near)
	if err != nil {
		return nil, fmt.Errorf("docs close in meaning: %w", err)
	}
	from, args := searchMatch(f.Query).docMatches()
	return withoutWords(ctx, r.db, ids, "(SELECT d.id FROM "+from+")", args...)
}

// docsOf keeps the docs f names.
func (q *pageQuery) docsOf(f docs.DocFilter) {
	if len(f.IDs) > 0 {
		q.where("d.id IN (SELECT value FROM json_each(?))", idsJSON(f.IDs))
	}
	if f.WorkspaceID != "" {
		q.where("d.project_id IN (SELECT id FROM projects WHERE workspace_id = ?)", f.WorkspaceID)
	}
	if f.ProjectID != "" {
		q.where("d.project_id = ?", f.ProjectID)
	}
	if f.FolderID != "" {
		q.where("d.folder_id = ?", f.FolderID)
	}
	q.where(trashClause(f.Trash))
	if !f.Trash && (f.Query != "" || !f.IncludeArchived) {
		q.where("d.archived = 0")
	}
}

// docsIn keeps what scope lets the caller see listed.
func (q *pageQuery) docsIn(scope docs.DocScope) {
	if cond, args := docScopeClause("d", scope); cond != "" {
		q.where(cond, args...)
	}
}

// docScopeClause keeps the docs of the table named alias that scope does; empty when it keeps all of them.
func docScopeClause(alias string, scope docs.DocScope) (string, []any) {
	var conds []string
	var args []any
	if !scope.All {
		conds, args = append(conds, alias+".project_id IN (SELECT value FROM json_each(?))"), append(args, idsJSON(scope.ProjectIDs))
	}
	if scope.Read != nil {
		cond, readArgs := readClause(alias, scope.Read)
		conds, args = append(conds, cond), append(args, readArgs...)
	}
	return strings.Join(conds, " AND "), args
}

// trashClause keeps the docs in the trash, or the live ones.
func trashClause(trash bool) string {
	if trash {
		return "d.deleted_at IS NOT NULL"
	}
	return "d.deleted_at IS NULL"
}

// readClause keeps what read reaches with only the clauses its turns need, so an unturned read uses the project index.
func readClause(alias string, read *permissions.DocReach) (string, []any) {
	cond, args := alias+".project_id IN (SELECT value FROM json_each(?))", []any{idsJSON(read.ProjectIDs)}
	if len(read.AllowedFolders)+len(read.DeniedFolders) > 0 {
		cond = `((` + cond + ` AND ` + alias + `.folder_id NOT IN (SELECT value FROM json_each(?))) OR ` + alias + `.folder_id IN (SELECT value FROM json_each(?)))`
		args = append(args, idsJSON(read.DeniedFolders), idsJSON(read.AllowedFolders))
	}
	if len(read.Allowed)+len(read.Denied) == 0 {
		return cond, args
	}
	return `((` + cond + ` AND ` + alias + `.id NOT IN (SELECT value FROM json_each(?))) OR ` + alias + `.id IN (SELECT value FROM json_each(?)))`,
		append(args, idsJSON(read.Denied), idsJSON(read.Allowed))
}

func toDoc(row sqlcgen.Doc) *docs.Doc {
	return &docs.Doc{
		ID:        row.ID,
		ProjectID: row.ProjectID.String,
		FolderID:  row.FolderID,
		Title:     row.Title,
		Body:      row.Body,
		Snippet:   row.Snippet,
		Version:   int(row.Version),
		Archived:  row.Archived != 0,
		Locked:    row.Locked != 0,
		CreatedBy: row.CreatedBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
		DeletedAt: unixPtrFromNull(row.DeletedAt),
		DeletedBy: row.DeletedBy,
	}
}

// toListedDoc is a doc as a list shows it, its Body left empty.
func toListedDoc(row sqlcgen.ListDocsByIDsRow) *docs.Doc {
	return toDoc(sqlcgen.Doc{
		ID: row.ID, ProjectID: row.ProjectID, FolderID: row.FolderID, Title: row.Title, Snippet: row.Snippet,
		Version: row.Version, Archived: row.Archived, Locked: row.Locked, CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, DeletedAt: row.DeletedAt, DeletedBy: row.DeletedBy,
	})
}

// docSnippet is the list preview stored beside a body.
func docSnippet(body string) string {
	return richtext.Snippet(body, docs.SnippetRunes)
}

func toDocs(rows []sqlcgen.Doc) []*docs.Doc {
	var out []*docs.Doc
	for _, row := range rows {
		out = append(out, toDoc(row))
	}
	return out
}

func soleEditor(id string) []string {
	if id == "" {
		return []string{}
	}
	return []string{id}
}

// insertDocVersion credits editors, the first as author; none is a write with no user behind it.
func insertDocVersion(ctx context.Context, q *sqlcgen.Queries, d *docs.Doc, editors []string, via string) error {
	author := ""
	if len(editors) > 0 {
		author = editors[0]
	}
	size, err := docSizer(q, d.ID).againstNewest(ctx, docVersionText(d.Title, d.Body))
	if err != nil {
		return fmt.Errorf("size doc version %s v%d: %w", d.ID, d.Version, err)
	}
	err = q.InsertDocVersion(ctx, sqlcgen.InsertDocVersionParams{
		DocID: d.ID, Version: int64(d.Version), Title: d.Title, Body: d.Body,
		AuthorID: author, EditorIds: idsJSON(editors), Via: via, WordsAdded: size.added, WordsRemoved: size.removed, RestoredFrom: restoredFromOf(d.RestoredFrom), CreatedAt: d.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert doc version %s v%d: %w", d.ID, d.Version, classifyWriteErr(err))
	}
	return nil
}

// writeSaveVersion appends the version a save makes, unless the doc already reads as its newest version, then prunes.
func writeSaveVersion(ctx context.Context, q *sqlcgen.Queries, d *docs.Doc, editors []string, via string) error {
	same, err := q.DocMatchesLatestVersion(ctx, sqlcgen.DocMatchesLatestVersionParams{ForDoc: d.ID, WantTitle: d.Title, WantBody: d.Body})
	if err != nil {
		return fmt.Errorf("compare doc %s with its newest version: %w", d.ID, err)
	}
	if same {
		return nil
	}
	if err := insertDocVersion(ctx, q, d, editors, via); err != nil {
		return err
	}
	err = docSizer(q, d.ID).pruned(ctx, func() error {
		return q.PruneDocVersions(ctx, sqlcgen.PruneDocVersionsParams{ForDoc: d.ID, Keep: docs.KeptUnnamedVersions})
	})
	if err != nil {
		return fmt.Errorf("prune doc %s versions: %w", d.ID, err)
	}
	return nil
}

// addAutoWatcher makes the person behind a save a watcher of the doc, unless they stopped watching it (ADR 0101).
func addAutoWatcher(ctx context.Context, q *sqlcgen.Queries, docID, userID string, at time.Time) error {
	if userID == "" {
		return nil
	}
	if err := q.AddAutoDocWatcher(ctx, sqlcgen.AddAutoDocWatcherParams{DocID: docID, UserID: userID, At: at.Unix()}); err != nil {
		return fmt.Errorf("add watcher %s to doc %s: %w", userID, docID, err)
	}
	return nil
}

func (r *DocsRepo) ListWatchers(ctx context.Context, docID string) ([]*docs.Watcher, error) {
	rows, err := r.q.ListDocWatchers(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list watchers of doc %s: %w", docID, err)
	}
	out := make([]*docs.Watcher, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.Watcher{UserID: row.UserID, Source: docs.WatcherSource(row.Source), CreatedAt: time.Unix(row.CreatedAt, 0).UTC()})
	}
	return out, nil
}

func (r *DocsRepo) SetWatching(ctx context.Context, docID, userID string, watching bool, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetDocWatching(ctx, sqlcgen.SetDocWatchingParams{
			DocID: docID, UserID: userID, Watching: boolToInt(watching), At: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("set %s watching doc %s: %w", userID, docID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// openSettle opens or moves d's settle window for its settler; first sticks once set, so a create stays a create.
func openSettle(ctx context.Context, q *sqlcgen.Queries, d *docs.Doc, first bool) error {
	if d.Settler == "" {
		return nil
	}
	err := q.UpsertDocSettle(ctx, sqlcgen.UpsertDocSettleParams{
		DocID: d.ID, DueAt: d.UpdatedAt.Add(docs.SettleWindow).Unix(), ActorID: d.Settler, First: boolToInt(first),
	})
	if err != nil {
		return fmt.Errorf("open settle window for doc %s: %w", d.ID, err)
	}
	return nil
}

// NextSettleDue is when the earliest open settle window closes; false when none is open.
func (r *DocsRepo) NextSettleDue(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.NextDocSettleDue(ctx)
	return nextAt(v, err, "next doc settle")
}

// SettleDue closes every window due by now and writes build's events for those whose doc is not archived.
func (r *DocsRepo) SettleDue(ctx context.Context, now time.Time, build func([]docs.SettledEvent) []eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListDueDocSettles(ctx, now.Unix())
		if err != nil {
			return fmt.Errorf("list due doc settles: %w", err)
		}
		if err := q.DeleteDueDocSettles(ctx, now.Unix()); err != nil {
			return fmt.Errorf("delete due doc settles: %w", err)
		}
		settled := make([]docs.SettledEvent, 0, len(rows))
		for _, row := range rows {
			settled = append(settled, docs.SettledEvent{
				Doc:   docs.WatchedDoc{ID: row.DocID, ProjectID: row.ProjectID.String, Title: row.Title},
				First: row.First == 1, ActorID: row.ActorID,
			})
		}
		return insertOutboxRows(ctx, tx, build(settled))
	})
}
