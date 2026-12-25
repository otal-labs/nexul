package exports_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/exports"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	storagetest "github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

const project = storagetest.GeneralProjectID

// gate is the access answers for the person exporting: every action held but those denied, and the docs reach names.
type gate struct {
	deny  map[permissions.Action]bool
	reach permissions.DocReach
	// unread is the action whose check fails to read, as a busy database would.
	unread permissions.Action
}

var errDisk = errors.New("read access: disk I/O error")

func (g gate) Require(_ context.Context, _ string, action permissions.Action) error {
	if g.unread == action {
		return errDisk
	}
	if g.deny[action] {
		return apperrs.ErrForbidden
	}
	return nil
}

func (g gate) RequireProject(ctx context.Context, _ string, action permissions.Action) error {
	return g.Require(ctx, "", action)
}

func (g gate) DocsWith(context.Context, string, string, permissions.Action) (permissions.DocReach, error) {
	return g.reach, nil
}

func as(ctx context.Context, userID string) context.Context {
	return identity.WithActor(ctx, identity.Actor{ID: userID, Session: true})
}

// seed fills the general project with what an export carries, and plants a SECRET- marker in everything it must not:
// a doc the reader is denied and its file, an archived doc, a deleted comment and the file it showed, a DM, another
// workspace's ticket and a session.
func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
UPDATE projects SET prefix = 'GEN' WHERE id = 'project-general';
INSERT INTO users (id, login, name, display_name, created_at, updated_at) VALUES
    ('u-alice', 'alice', 'alice', 'Alice Acme', 0, 0), ('u-bob', 'bob', 'bob', 'Bob Acme', 0, 0);
INSERT INTO tickets (id, title, body, status, project_id, number, developer, priority, created_at, updated_at) VALUES
    ('t-1', 'Fix the login page', 'It loops.', 'open', 'project-general', 1, 'u-alice', 4, 10, 10),
    ('t-2', 'Ship the release', '', 'done', 'project-general', 2, '', 0, 20, 20);
INSERT INTO ticket_labels (ticket_id, label) VALUES ('t-1', 'ui'), ('t-1', 'backend');
INSERT INTO ticket_fields (id, project_id, name, kind, removed, created_at) VALUES
    ('f-1', 'project-general', 'Customer', 'text', 0, 0), ('f-2', 'project-general', 'Old', 'text', 1, 0);
INSERT INTO ticket_field_values (ticket_id, field_id, value) VALUES ('t-1', 'f-1', 'Acme'), ('t-1', 'f-2', 'SECRET-REMOVED-FIELD');
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-1', 'blocked_by', 't-2', 0), ('t-1', 'parent', 't-2', 0);
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES
    ('c-1', 'workspace-default', 'ticket_thread', 't-1', 'u-alice', 0, 0),
    ('c-dm', 'workspace-default', 'dm', NULL, 'u-bob', 0, 0);
INSERT INTO conversation_participants (conversation_id, user_id, created_at) VALUES ('c-dm', 'u-bob', 0);
INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at, deleted_at) VALUES
    ('m-1', 'c-1', 'u-bob', 'Reproduced it.', 30, 30, NULL),
    ('m-2', 'c-1', 'u-bob', 'SECRET-DELETED-COMMENT', 31, 31, 32),
    ('m-dm', 'c-dm', 'u-bob', 'SECRET-DM', 33, 33, NULL),
    ('m-img', 'c-1', 'u-bob', '![shot](/api/attachments/a-deleted)', 34, 34, 35),
    ('m-log', 'c-1', 'u-bob', 'The log: /api/attachments/a-live', 36, 36, NULL);
INSERT INTO docs (id, title, body, body_md, project_id, folder_id, archived, created_at, updated_at) VALUES
    ('d-1', 'Release plan', '', 'Ship on Friday.', 'project-general', 'folder-general-main', 0, 40, 40),
    ('d-denied', 'Salaries', '', 'SECRET-DENIED-DOC', 'project-general', 'folder-general-main', 0, 41, 41),
    ('d-archived', 'Old plan', '', 'SECRET-ARCHIVED-DOC', 'project-general', 'folder-general-main', 1, 42, 42);
INSERT INTO attachments (id, ticket_id, doc_id, name, content_type, size, data, created_at) VALUES
    ('a-1', 't-1', NULL, 'shot.png', 'image/png', 7, CAST('PNGDATA' AS BLOB), 0),
    ('a-2', NULL, 'd-1', 'notes.txt', 'text/plain', 8, CAST('NOTEDATA' AS BLOB), 0),
    ('a-3', NULL, 'd-denied', 'pay.csv', 'text/csv', 18, CAST('SECRET-DENIED-FILE' AS BLOB), 0);
INSERT INTO attachments (id, conversation_id, name, content_type, size, data, created_at) VALUES
    ('a-deleted', 'c-1', 'SECRET-leak.png', 'image/png', 19, CAST('SECRET-DELETED-FILE' AS BLOB), 0),
    ('a-live', 'c-1', 'run.log', 'text/plain', 7, CAST('LOGDATA' AS BLOB), 0);
INSERT INTO workspaces (id, name, created_at, updated_at) VALUES ('ws-other', 'Other', 0, 0);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-other', 'Other', 'OTH', 0, 'ws-other', 0, 0);
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES ('other-open', 'p-other', 'Open', 0, 'backlog', '', 0, 0);
INSERT INTO tickets (id, title, status, project_id, number, created_at, updated_at) VALUES ('t-other', 'SECRET-OTHER-WORKSPACE', 'other-open', 'p-other', 1, 1, 1);
INSERT INTO sessions (id, user_id, token_hash, client, created_at, last_active_at, expires_at) VALUES ('s-1', 'u-alice', 'SECRET-SESSION', 'web', 0, 0, 0);
`)
	require.NoError(t, err)
}

// open is a migrated database with the general project, and the store over it.
func open(t *testing.T) (*storage.Store, *sql.DB) {
	db := migrated.DB(t)
	return storage.New(db, []byte("0123456789abcdef0123456789abcdef")), db
}

func newService(t *testing.T, store *storage.Store, g gate) *exports.Service {
	return exports.NewService(exports.Deps{Repo: store.ProjectExports, Reader: store.ProjectExports, Gate: g, Dir: t.TempDir()})
}

var reader = gate{reach: permissions.DocReach{ProjectIDs: []string{project}, Denied: []string{"d-denied"}}}

// written starts an export as alice, runs the loop once, and opens the zip.
func written(t *testing.T, svc *exports.Service) (*exports.Export, map[string][]byte) {
	t.Helper()
	ctx := as(t.Context(), "u-alice")
	started, err := svc.Start(ctx, project)
	require.NoError(t, err)
	svc.Pass(t.Context())
	f, e, err := svc.Download(identitytest.OwnDevice(ctx), started.ID)
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	info, err := f.Stat()
	require.NoError(t, err)
	z, err := zip.NewReader(f, info.Size())
	require.NoError(t, err)
	entries := map[string][]byte{}
	for _, entry := range z.File {
		r, err := entry.Open()
		require.NoError(t, err)
		entries[entry.Name], err = io.ReadAll(r)
		require.NoError(t, err)
	}
	return e, entries
}

func lines[T any](t *testing.T, b []byte) []T {
	t.Helper()
	var out []T
	scan := bufio.NewScanner(bytes.NewReader(b))
	for scan.Scan() {
		var v T
		require.NoError(t, json.Unmarshal(scan.Bytes(), &v))
		out = append(out, v)
	}
	return out
}

func TestStart_RefusesAnyoneWhoMayNotExportTheProject(t *testing.T) {
	tests := []struct {
		name string
		ctx  func(context.Context) context.Context
		deny permissions.Action
		want error
	}{
		{"no export permission", func(c context.Context) context.Context { return as(c, "u-alice") }, permissions.WorkspacesExport, apperrs.ErrForbidden},
		{"no tickets:read in the project", func(c context.Context) context.Context { return as(c, "u-alice") }, permissions.TicketsRead, apperrs.ErrForbidden},
		{"an automation, not a person", func(c context.Context) context.Context {
			return identity.WithActor(c, identity.Actor{Automation: &identity.AutomationRef{ID: "auto-1"}})
		}, "", apperrs.ErrUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := migrated.Store(t)
			svc := newService(t, store, gate{deny: map[permissions.Action]bool{tt.deny: true}})
			_, err := svc.Start(tt.ctx(t.Context()), project)
			require.ErrorIs(t, err, tt.want)
			list, err := store.ProjectExports.Live(t.Context())
			require.NoError(t, err)
			assert.Empty(t, list, "a refused start queues nothing")
		})
	}
	t.Run("a second start while one is queued", func(t *testing.T) {
		svc := newService(t, migrated.Store(t), gate{})
		_, err := svc.Start(as(t.Context(), "u-alice"), project)
		require.NoError(t, err)
		_, err = svc.Start(as(t.Context(), "u-bob"), project)
		require.ErrorIs(t, err, apperrs.ErrConflict)
	})
}

// TestExport_HoldsWhatItsCreatorMayReadAndNothingElse greps every byte of the zip for the planted secrets.
func TestExport_HoldsWhatItsCreatorMayReadAndNothingElse(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	e, entries := written(t, newService(t, store, reader))

	var all []byte
	for name, b := range entries {
		all = append(append(all, name...), b...)
	}
	assert.NotContains(t, string(all), "SECRET-", "a denied doc, its file, an archived doc, a deleted comment, a DM, another workspace or a session leaked")
	assert.Equal(t, exports.Counts{Tickets: 2, Comments: 2, Docs: 1, Files: 3}, e.Counts)

	tickets := lines[exports.Ticket](t, entries["tickets.ndjson"])
	require.Len(t, tickets, 2)
	first := tickets[0]
	assert.Equal(t, "GEN-1", first.Key)
	assert.Equal(t, exports.StatusRef{Name: "Open", Kind: "backlog"}, first.Status)
	assert.Equal(t, []string{"backend", "ui"}, first.Labels)
	assert.Equal(t, map[string]string{"Customer": "Acme"}, first.Fields)
	assert.Equal(t, []string{"t-2"}, first.BlockedBy)
	assert.Equal(t, "t-2", first.Parent, "a sub-ticket names its parent")
	assert.Equal(t, "urgent", first.Priority, "priority is written by name, as an import reads it")
	assert.Empty(t, tickets[1].Priority, "no priority is left out")
	assert.Equal(t, exports.Person{Username: "alice", Name: "Alice Acme"}, first.Assignee)
	require.Len(t, first.Files, 2, "the ticket's own file and the one a live message in its thread names")
	assert.Equal(t, []byte("PNGDATA"), entries[first.Files[0].Path])
	assert.Equal(t, []byte("LOGDATA"), entries[first.Files[1].Path])

	comments := lines[exports.Comment](t, entries["comments.ndjson"])
	require.Len(t, comments, 2)
	assert.Equal(t, "t-1", comments[0].TicketSourceID)
	assert.Equal(t, "Bob Acme", comments[0].Author.Name)

	docs := lines[exports.Doc](t, entries["docs.ndjson"])
	require.Len(t, docs, 1)
	assert.Equal(t, "Main", docs[0].Folder)
	assert.Equal(t, []byte("Ship on Friday."), entries[docs[0].Path])
	require.Len(t, docs[0].Files, 1)
	assert.Equal(t, []byte("NOTEDATA"), entries[docs[0].Files[0].Path])

	var m map[string]any
	require.NoError(t, json.Unmarshal(entries["manifest.json"], &m))
	assert.Equal(t, exports.Format, m["format"])
}

// deletesMeanwhile is a store whose file id is deleted between the list of files and its bytes.
type deletesMeanwhile struct {
	exports.Reader
	db *sql.DB
	id string
}

func (d deletesMeanwhile) FileData(ctx context.Context, id string) ([]byte, error) {
	if id == d.id {
		if _, err := d.db.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	return d.Reader.FileData(ctx, id)
}

func TestExport_AFileDeletedWhileItIsWritten_IsLeftOut(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	e, entries := written(t, exports.NewService(exports.Deps{
		Repo: store.ProjectExports, Reader: deletesMeanwhile{store.ProjectExports, db, "a-1"}, Gate: reader, Dir: t.TempDir(),
	}))
	assert.Equal(t, 2, e.Counts.Files)
	files := lines[exports.Ticket](t, entries["tickets.ndjson"])[0].Files
	require.Len(t, files, 1)
	assert.Equal(t, "run.log", files[0].Name)
}

func TestExport_WhenTheFilesCheckCannotBeRead_NeverCompletesWithoutThem(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	unread := reader
	unread.unread = "attachments:read"
	svc := newService(t, store, unread)
	started, err := svc.Start(as(t.Context(), "u-alice"), project)
	require.NoError(t, err)
	svc.Pass(t.Context())
	e, err := svc.Get(as(t.Context(), "u-alice"), started.ID)
	require.NoError(t, err)
	assert.NotEqual(t, exports.StateCompleted, e.State)
}

func TestDownload_IsItsCreatorsAloneUntilItExpires(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	dir := t.TempDir()
	with := func(g gate) *exports.Service {
		return exports.NewService(exports.Deps{Repo: store.ProjectExports, Reader: store.ProjectExports, Gate: g, Dir: dir})
	}
	svc := with(reader)
	now := time.Now()
	exports.SetClock(svc, func() time.Time { return now })
	e, _ := written(t, svc)

	_, _, err := svc.Download(identitytest.OwnDevice(as(t.Context(), "u-bob")), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "another person who may export still cannot download it")
	_, _, err = svc.Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), "AAAAAAAAAAAAAAAAAAAAAAAAAA")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	held := with(gate{deny: map[permissions.Action]bool{permissions.WorkspacesExport: true}})
	_, _, err = held.Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "its creator, once they no longer hold workspaces:export")
	lost := with(gate{deny: map[permissions.Action]bool{permissions.TicketsRead: true}})
	_, _, err = lost.Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "its creator, once they can no longer read the project")
	list, err := lost.List(as(t.Context(), "u-alice"), "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Empty(t, list[0].DownloadURL, "nor is the link offered")
	unread := with(gate{unread: permissions.TicketsRead})
	_, _, err = unread.Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), e.ID)
	require.ErrorIs(t, err, errDisk, "a check that could not be read is not a refusal")

	now = now.Add(exports.KeepFor + time.Minute)
	svc.Pass(t.Context())
	_, _, err = svc.Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	got, err := store.ProjectExports.Get(t.Context(), e.ID)
	require.NoError(t, err)
	assert.Equal(t, exports.StateExpired, got.State)
}

func TestDownload_OutlivesTheProjectItsCreatorDeleted(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	dir := t.TempDir()
	service := func(g gate) *exports.Service {
		return exports.NewService(exports.Deps{Repo: store.ProjectExports, Reader: store.ProjectExports, Gate: g, Dir: dir})
	}
	e, _ := written(t, service(reader))
	_, err := db.Exec(`PRAGMA foreign_keys=OFF; DELETE FROM projects WHERE id = ?`, project)
	require.NoError(t, err)

	f, _, err := service(gate{deny: map[permissions.Action]bool{permissions.TicketsRead: true}}).Download(identitytest.OwnDevice(as(t.Context(), "u-alice")), e.ID)
	require.NoError(t, err, "a deleted project refuses everyone, and this is what its creator kept of it")
	require.NoError(t, f.Close())
}

// pages records the largest page the writer took from each read, which a read of a whole table would blow past.
type pages struct {
	exports.Reader
	largest map[string]int
}

func (p *pages) note(name string, n int) {
	p.largest[name] = max(p.largest[name], n)
}

func (p *pages) Tickets(ctx context.Context, projectID string, after exports.Cursor, n int) ([]exports.Ticket, exports.Cursor, error) {
	out, next, err := p.Reader.Tickets(ctx, projectID, after, n)
	p.note("tickets", len(out))
	return out, next, err
}

func (p *pages) Comments(ctx context.Context, threads []string, after exports.Cursor, n int) ([]exports.Comment, exports.Cursor, error) {
	out, next, err := p.Reader.Comments(ctx, threads, after, n)
	p.note("comments", len(out))
	return out, next, err
}

func (p *pages) Docs(ctx context.Context, projectID string, read permissions.DocReach, after exports.Cursor, n int) ([]exports.Doc, exports.Cursor, error) {
	out, next, err := p.Reader.Docs(ctx, projectID, read, after, n)
	p.note("docs", len(out))
	return out, next, err
}

func TestExport_ReadsEveryTableInPagesNoLargerThanItsPageSize(t *testing.T) {
	store, db := open(t)
	var b strings.Builder
	for i := range 7 {
		id := string(rune('a' + i))
		b.WriteString(`INSERT INTO tickets (id, title, status, position, project_id, number, created_at, updated_at) VALUES ('t-` + id + `', 't', 'open', ` + strconv.Itoa(10+i) + `, 'project-general', 1, 5, 5);
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-` + id + `', 'workspace-default', 'ticket_thread', 't-` + id + `', 'u-1', 0, 0);
INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES ('m-` + id + `1', 'c-` + id + `', 'u-1', 'x', 1, 1), ('m-` + id + `2', 'c-` + id + `', 'u-1', 'x', 1, 1);
INSERT INTO docs (id, title, body, body_md, project_id, folder_id, created_at, updated_at) VALUES ('d-` + id + `', 'd', '', 'x', 'project-general', 'folder-general-main', 5, 5);
`)
	}
	_, err := db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'u1', 0, 0);` + b.String())
	require.NoError(t, err)
	read := &pages{Reader: store.ProjectExports, largest: map[string]int{}}
	svc := exports.NewService(exports.Deps{Repo: store.ProjectExports, Reader: read, Gate: gate{reach: permissions.DocReach{ProjectIDs: []string{project}}}, Dir: t.TempDir()})
	exports.SetPageSize(svc, 3)

	e, _ := written(t, svc)

	assert.Equal(t, exports.Counts{Tickets: 7, Comments: 14, Docs: 7}, e.Counts, "every row came through the pages")
	assert.Equal(t, map[string]int{"tickets": 3, "comments": 3, "docs": 3}, read.largest)
}

// TestExport_KeepsEveryPathSegmentUnderTheFileNameLimit: a title of emoji is four bytes a character, and a segment
// over 255 bytes fails to extract on common file systems.
func TestExport_KeepsEveryPathSegmentUnderTheFileNameLimit(t *testing.T) {
	store, db := open(t)
	long := strings.Repeat("🚀", 120)
	_, err := db.Exec(`INSERT INTO docs (id, title, body, body_md, project_id, folder_id, created_at, updated_at) VALUES ('d-1', ?, '', 'x', 'project-general', 'folder-general-main', 1, 1);
INSERT INTO attachments (id, doc_id, name, content_type, size, data, created_at) VALUES ('a-1', 'd-1', ?, 'image/png', 1, CAST('x' AS BLOB), 0);`, long, long+".png")
	require.NoError(t, err)

	_, entries := written(t, newService(t, store, gate{reach: permissions.DocReach{ProjectIDs: []string{project}}}))

	require.Len(t, entries, 6, "manifest, three streams, the doc and its file")
	for name := range entries {
		for _, segment := range strings.Split(name, "/") {
			assert.LessOrEqual(t, len(segment), 255, name)
			assert.True(t, utf8.ValidString(segment), "a segment cut inside a character: %q", segment)
		}
	}
}

// TestExport_KeepsOneZipPerProjectPerPerson: exporting again expires the earlier zip, so repeated clicks or an agent's
// loop never stack files on the disk the database writes to.
func TestExport_KeepsOneZipPerProjectPerPerson(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	dir := t.TempDir()
	svc := exports.NewService(exports.Deps{Repo: store.ProjectExports, Reader: store.ProjectExports, Gate: reader, Dir: dir})
	var last *exports.Export
	for range 5 {
		var err error
		last, err = svc.Start(as(t.Context(), "u-alice"), project)
		require.NoError(t, err)
		svc.Pass(t.Context())
	}

	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, last.ID+".zip", files[0].Name())
	list, err := store.ProjectExports.ListByWorkspace(t.Context(), "workspace-default", 10)
	require.NoError(t, err)
	states := map[exports.State]int{}
	for _, e := range list {
		states[e.State]++
	}
	assert.Equal(t, map[exports.State]int{exports.StateCompleted: 1, exports.StateExpired: 4}, states)
}

func TestExport_RefusesToFillTheDiskUnderTheDatabase(t *testing.T) {
	store, db := open(t)
	seed(t, db)
	svc := newService(t, store, reader)
	low := func(string) (uint64, error) { return 100 << 20, nil }

	exports.SetFreeSpace(svc, low)
	_, err := svc.Start(as(t.Context(), "u-alice"), project)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "under 1 GB free")

	exports.SetFreeSpace(svc, func(string) (uint64, error) { return 10 << 30, nil })
	e, err := svc.Start(as(t.Context(), "u-alice"), project)
	require.NoError(t, err)
	exports.SetFreeSpace(svc, low)
	svc.Pass(t.Context())
	got, err := store.ProjectExports.Get(t.Context(), e.ID)
	require.NoError(t, err)
	assert.Equal(t, exports.StateFailed, got.State, "the disk filled while it waited")
	assert.Contains(t, got.Error, "under 1 GB free")
}
