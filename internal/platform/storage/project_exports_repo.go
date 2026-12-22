package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var (
	_ exports.Repo   = (*ProjectExportsRepo)(nil)
	_ exports.Reader = (*ProjectExportsRepo)(nil)
)

// ProjectExportsRepo backs exports.Repo with the project_exports table, and exports.Reader with bounded pages over a
// project's tickets, comments, docs and attachments, each read outside any write transaction.
type ProjectExportsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *ProjectExportsRepo) Create(ctx context.Context, e *exports.Export) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateProjectExport(ctx, sqlcgen.CreateProjectExportParams{
			ID: e.ID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID, State: string(e.State), CreatedBy: e.CreatedBy,
			CreatedAt: e.CreatedAt.Unix(), UpdatedAt: e.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert export %s: %w", e.ID, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *ProjectExportsRepo) Get(ctx context.Context, id string) (*exports.Export, error) {
	row, err := r.q.GetProjectExport(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get export %s: %w", id, notFoundIfNoRows(err))
	}
	return toExport(row), nil
}

func (r *ProjectExportsRepo) ListByWorkspace(ctx context.Context, workspaceID string, limit int) ([]*exports.Export, error) {
	rows, err := r.q.ListProjectExportsByWorkspace(ctx, sqlcgen.ListProjectExportsByWorkspaceParams{WorkspaceID: workspaceID, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list exports of workspace %s: %w", workspaceID, err)
	}
	return toExports(rows), nil
}

func (r *ProjectExportsRepo) Live(ctx context.Context) ([]*exports.Export, error) {
	rows, err := r.q.ListLiveProjectExports(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live exports: %w", err)
	}
	return toExports(rows), nil
}

func (r *ProjectExportsRepo) Move(ctx context.Context, e *exports.Export, from exports.State, evts ...eventbus.OutboxEvent) (bool, error) {
	var expires sql.NullInt64
	if e.ExpiresAt != nil {
		expires = sql.NullInt64{Int64: e.ExpiresAt.Unix(), Valid: true}
	}
	moved := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MoveProjectExport(ctx, sqlcgen.MoveProjectExportParams{
			State: string(e.State), Tickets: int64(e.Counts.Tickets), Comments: int64(e.Counts.Comments),
			Docs: int64(e.Counts.Docs), Files: int64(e.Counts.Files), Size: e.Size, Error: e.Error,
			UpdatedAt: e.UpdatedAt.Unix(), ExpiresAt: expires, ID: e.ID, FromState: string(from),
		})
		if err != nil {
			return fmt.Errorf("move export %s to %s: %w", e.ID, e.State, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		moved = true
		return insertOutboxRows(ctx, tx, evts)
	})
	return moved, err
}

func (r *ProjectExportsRepo) Project(ctx context.Context, id string) (exports.Project, error) {
	row, err := r.q.ExportProject(ctx, id)
	if err != nil {
		return exports.Project{}, fmt.Errorf("read project %s: %w", id, notFoundIfNoRows(err))
	}
	return exports.Project{ID: row.ID, Name: row.Name, Prefix: row.Prefix, WorkspaceID: row.WorkspaceID, WorkspaceName: row.WorkspaceName}, nil
}

// addLabelsAndFields fills in out, where at places each of ids.
func (r *ProjectExportsRepo) addLabelsAndFields(ctx context.Context, projectID string, ids []string, out []exports.Ticket, at map[string]int) error {
	labels, err := r.q.ExportTicketLabels(ctx, idsJSON(ids))
	if err != nil {
		return fmt.Errorf("read ticket labels: %w", err)
	}
	for _, l := range labels {
		t := &out[at[l.TicketID]]
		t.Labels = append(t.Labels, l.Label)
	}
	fields, err := r.q.ExportTicketFieldValues(ctx, sqlcgen.ExportTicketFieldValuesParams{TicketIds: idsJSON(ids), ProjectID: projectID})
	if err != nil {
		return fmt.Errorf("read ticket fields: %w", err)
	}
	for _, f := range fields {
		t := &out[at[f.TicketID]]
		if t.Fields == nil {
			t.Fields = map[string]string{}
		}
		t.Fields[f.Name] = f.Value
	}
	return nil
}

// Tickets reads one page, then its labels, links and people's names in one statement each.
func (r *ProjectExportsRepo) Tickets(ctx context.Context, projectID string, after exports.Cursor, n int) ([]exports.Ticket, exports.Cursor, error) {
	rows, err := r.q.ExportTicketsPage(ctx, sqlcgen.ExportTicketsPageParams{
		ProjectID: nullString(projectID), AfterAt: after.At, AfterID: after.ID, PageSize: int64(n),
	})
	if err != nil || len(rows) == 0 {
		return nil, after, err
	}
	ids, logins := make([]string, 0, len(rows)), []string{}
	for _, row := range rows {
		ids = append(ids, row.ID)
		logins = append(logins, row.Developer, row.Tester, row.ReporterLogin)
	}
	links, err := r.q.ExportTicketLinks(ctx, idsJSON(ids))
	if err != nil {
		return nil, after, fmt.Errorf("read ticket links: %w", err)
	}
	people, err := r.q.ExportPeople(ctx, idsJSON(slices.Compact(slices.Sorted(slices.Values(logins)))))
	if err != nil {
		return nil, after, fmt.Errorf("read people: %w", err)
	}
	names := make(map[string]string, len(people))
	for _, p := range people {
		names[p.Login] = p.Name
	}
	person := func(login string) exports.Person {
		if login == "" {
			return exports.Person{}
		}
		return exports.Person{Username: login, Name: names[login]}
	}
	out := make([]exports.Ticket, 0, len(rows))
	at := make(map[string]int, len(rows))
	for i, row := range rows {
		at[row.ID] = i
		key := ""
		if row.Prefix != "" && row.Number > 0 {
			key = fmt.Sprintf("%s-%d", row.Prefix, row.Number)
		}
		out = append(out, exports.Ticket{
			SourceID: row.ID, Key: key, Title: row.Title, Body: row.Body,
			Status: exports.StatusRef{Name: row.StatusName, Kind: row.StatusKind}, Type: row.TypeName, Category: row.Category,
			Assignee: person(row.Developer), Tester: person(row.Tester), Reporter: person(row.ReporterLogin), DueOn: row.DueOn,
			Priority:  string(tickets.PriorityOfRank(row.Priority)),
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(), Conversation: row.ConversationID,
		})
	}
	if err := r.addLabelsAndFields(ctx, projectID, ids, out, at); err != nil {
		return nil, after, err
	}
	for _, l := range links {
		addLink(&out[at[l.TicketID]], l.Kind, l.TargetID)
	}
	last := rows[len(rows)-1]
	return out, exports.Cursor{At: last.CreatedAt, ID: last.ID}, nil
}

// addLink files one of a ticket's links under its kind: found_in, parent, or else blocked_by.
func addLink(t *exports.Ticket, kind, targetID string) {
	switch kind {
	case "found_in":
		t.FoundIn = targetID
	case "parent":
		t.Parent = targetID
	default:
		t.BlockedBy = append(t.BlockedBy, targetID)
	}
}

func (r *ProjectExportsRepo) Comments(ctx context.Context, conversationIDs []string, after exports.Cursor, n int) ([]exports.Comment, exports.Cursor, error) {
	rows, err := r.q.ExportCommentsPage(ctx, sqlcgen.ExportCommentsPageParams{
		ConversationIds: idsJSON(conversationIDs), AfterAt: after.At, AfterID: after.ID, PageSize: int64(n),
	})
	if err != nil || len(rows) == 0 {
		return nil, after, err
	}
	out := make([]exports.Comment, 0, len(rows))
	for _, row := range rows {
		out = append(out, exports.Comment{
			SourceID: row.ID, Body: row.Body, Author: exports.Person{Username: row.AuthorLogin, Name: row.AuthorName},
			AuthorKind: row.AuthorKind, AttachmentID: row.AttachmentID, At: time.Unix(row.CreatedAt, 0).UTC(),
			Conversation: row.ConversationID,
		})
	}
	last := rows[len(rows)-1]
	return out, exports.Cursor{At: last.CreatedAt, ID: last.ID}, nil
}

// Docs pages the project's live docs that read reaches.
// hand-written: sqlc cannot express the access clause, whose terms depend on which turns read carries.
func (r *ProjectExportsRepo) Docs(ctx context.Context, projectID string, read permissions.DocReach, after exports.Cursor, n int) ([]exports.Doc, exports.Cursor, error) {
	cond, args := readClause(&read)
	query := `SELECT d.id, d.title, d.body_md, d.folder_id, d.created_at, d.updated_at FROM docs d
WHERE d.project_id = ? AND d.archived = 0 AND d.deleted_at IS NULL AND ` + cond + `
    AND (d.created_at > ? OR (d.created_at = ? AND d.id > ?))
ORDER BY d.created_at, d.id LIMIT ?`
	args = append([]any{projectID}, append(args, after.At, after.At, after.ID, n)...)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, after, fmt.Errorf("page docs: %w", err)
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read; closing read-only rows loses nothing
	var out []exports.Doc
	var created, updated int64
	for rows.Next() {
		var d exports.Doc
		if err := rows.Scan(&d.SourceID, &d.Title, &d.Body, &d.FolderID, &created, &updated); err != nil {
			return nil, after, fmt.Errorf("scan doc: %w", err)
		}
		d.CreatedAt, d.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
		after = exports.Cursor{At: created, ID: d.SourceID}
		out = append(out, d)
	}
	return out, after, rows.Err()
}

func (r *ProjectExportsRepo) Folders(ctx context.Context, projectID string) ([]exports.Folder, error) {
	rows, err := r.q.ExportDocFolders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]exports.Folder, 0, len(rows))
	for _, row := range rows {
		out = append(out, exports.Folder{ID: row.ID, Name: row.Name, ParentID: row.ParentID})
	}
	return out, nil
}

func (r *ProjectExportsRepo) Files(ctx context.Context, ticketIDs, docIDs, conversationIDs []string) ([]exports.File, error) {
	rows, err := r.q.ExportAttachmentsOf(ctx, sqlcgen.ExportAttachmentsOfParams{
		TicketIds: idsJSON(ticketIDs), DocIds: idsJSON(docIDs), ConversationIds: idsJSON(conversationIDs),
	})
	if err != nil {
		return nil, err
	}
	out := make([]exports.File, 0, len(rows))
	for _, row := range rows {
		owner := row.TicketID + row.DocID + row.ConversationID
		out = append(out, exports.File{ID: row.ID, Name: row.Name, Owner: owner})
	}
	return out, nil
}

func (r *ProjectExportsRepo) FileData(ctx context.Context, id string) ([]byte, error) {
	data, err := r.q.ExportAttachmentData(ctx, id)
	if err != nil {
		return nil, notFoundIfNoRows(err)
	}
	return data, nil
}

func toExports(rows []sqlcgen.ProjectExport) []*exports.Export {
	out := make([]*exports.Export, 0, len(rows))
	for _, row := range rows {
		out = append(out, toExport(row))
	}
	return out
}

func toExport(row sqlcgen.ProjectExport) *exports.Export {
	e := &exports.Export{
		ID: row.ID, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, State: exports.State(row.State), CreatedBy: row.CreatedBy,
		Counts: exports.Counts{Tickets: int(row.Tickets), Comments: int(row.Comments), Docs: int(row.Docs), Files: int(row.Files)},
		Size:   row.Size, Error: row.Error, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.ExpiresAt.Valid {
		at := time.Unix(row.ExpiresAt.Int64, 0).UTC()
		e.ExpiresAt = &at
	}
	return e
}
