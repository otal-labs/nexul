package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// A doc shared by link through the real router and SQLite: only the Owner's own session mints one (their token and an
// editor's session are refused); a stranger reads the doc's text and nothing else, never a site's search, llms.txt, MCP
// or a file; the link answers exactly as a missing page once the doc is archived or trashed, its workspace archived, the
// link expired or revoked; and the list shows who made it and the day it was last opened, never the link.
func TestShareLinks_ThroughTheRouter(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	_, ownerToken := signedInOwner(t, store, svc)
	editorToken := signedInEditor(t, store, svc)
	owner, err := svc.authSvc.CreateSession(t.Context(), "u-alice")
	require.NoError(t, err)
	editor, err := svc.authSvc.CreateSession(t.Context(), "u-dana")
	require.NoError(t, err)

	private := createDoc(t, h, ownerToken, `{"project_id":"project-general","title":"Secret roadmap","body":"hidden plans"}`)
	spec := createDoc(t, h, ownerToken, `{"project_id":"project-general","title":"Acme spec","body":"Ship in May."}`)
	file := uploadFile(t, svc, spec.ID)
	rec := callAPI(t, h, http.MethodPut, "/api/docs/"+spec.ID, ownerToken, `{"title":"Acme spec","body":"Ship in May. See [the roadmap](/docs/`+private.ID+`).\n\n![shot](/api/attachments/`+file+`)"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	links := "/api/docs/" + spec.ID + "/share-links"
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, links, ownerToken, `{}`).Code, "a token never mints a link")
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, links, editor, `{}`).Code, "docs:write is not docs:publish")
	rec = callAPI(t, h, http.MethodPost, links, owner, `{"expires_in_days":7}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	link := mustJSON[docs.CreatedShareLink](t, rec)
	path := link.URL[strings.Index(link.URL, "/pub/"):]
	require.Regexp(t, `^/pub/[A-Za-z0-9_-]{43}/$`, path)

	visited := time.Now().UTC().Format(time.DateOnly)
	page := visit(h, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	assert.Contains(t, page.Body.String(), "Ship in May.")
	for _, leak := range []string{private.ID, "Secret roadmap", file, "/files/", `role="search"`} {
		assert.NotContains(t, page.Body.String(), leak)
	}
	assert.Equal(t, "noindex, nofollow", page.Header().Get("X-Robots-Tag"))
	assert.Equal(t, "no-store", page.Header().Get("Cache-Control"))
	assert.Equal(t, http.StatusOK, visit(h, http.MethodGet, path+spec.ID+".md", "").Code)
	for _, closed := range []string{path + "llms.txt", path + "search?q=ship", path + spec.ID + "/files/" + file, path + private.ID} {
		assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, closed, "").Code, closed)
	}
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodPost, path+"mcp", mcpCall("list_pages", `{}`)).Code)

	listed := mustJSON[[]map[string]any](t, callAPI(t, h, http.MethodGet, links, editorToken, ""))
	require.Len(t, listed, 1)
	assert.Equal(t, "u-alice", listed[0]["created_by"])
	assert.Contains(t, []any{visited, time.Now().UTC().Format(time.DateOnly)}, listed[0]["last_used_on"], "the day of the visit, or the next if it turned meanwhile")
	assert.NotContains(t, listed[0], "url", "nothing shows the link again")

	missing := visit(h, http.MethodGet, "/pub/"+strings.Repeat("A", 43)+"/", "")
	require.Equal(t, http.StatusNotFound, missing.Code)
	gone := func(why string) {
		t.Helper()
		rec := visit(h, http.MethodGet, path, "")
		assert.Equal(t, missing.Code, rec.Code, why)
		assert.Equal(t, missing.Body.String(), rec.Body.String(), why)
	}

	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPost, "/api/docs/"+spec.ID+"/archive", ownerToken, "").Code)
	gone("an archived doc")
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, "/api/docs/"+spec.ID+"/restore", editorToken, "").Code, "restoring revives the link")
	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPost, "/api/docs/"+spec.ID+"/restore", ownerToken, "").Code)
	require.Equal(t, http.StatusNoContent, callAPI(t, h, http.MethodDelete, "/api/docs/"+spec.ID, ownerToken, "").Code)
	gone("a trashed doc")
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, "/api/docs/trash/"+spec.ID+"/restore", editorToken, "").Code)
	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPost, "/api/docs/trash/"+spec.ID+"/restore", ownerToken, "").Code)
	archivedAt := time.Now()
	require.NoError(t, store.Workspaces.SetArchived(t.Context(), "workspace-default", &archivedAt, archivedAt))
	gone("an archived workspace")
	require.NoError(t, store.Workspaces.SetArchived(t.Context(), "workspace-default", nil, time.Now()))
	require.Equal(t, http.StatusOK, visit(h, http.MethodGet, path, "").Code)

	_, err = db.Exec(`UPDATE doc_share_links SET expires_at = ?`, time.Now().Unix())
	require.NoError(t, err)
	gone("an expired link")
	assert.Empty(t, mustJSON[[]map[string]any](t, callAPI(t, h, http.MethodGet, links, ownerToken, "")), "an expired link is not live")
	_, err = db.Exec(`UPDATE doc_share_links SET expires_at = ?`, time.Now().Add(time.Hour).Unix())
	require.NoError(t, err)

	revoke := links + "/" + link.ID + "/revoke"
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, revoke, editorToken, "").Code)
	require.Equal(t, http.StatusNoContent, callAPI(t, h, http.MethodPost, revoke, ownerToken, "").Code, "revoking needs no session")
	gone("a revoked link")
	var hashes int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM doc_share_links`).Scan(&hashes))
	assert.Zero(t, hashes)
}

// A role holding Publish in the project is refused, through the real access rules, on a doc or a folder whose own rule
// denies it: no link is made or revoked on that doc, and that folder is not published.
func TestShareLinks_ADenyOnTheDocOrFolderBeatsTheProject(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, ownerToken := signedInOwner(t, store, svc)
	ctx := t.Context()
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-erin", Provider: auth.ProviderGitHub, ProviderUserID: "erin", Login: "erin"})
	require.NoError(t, err)
	now := time.Now()
	publish := permissions.SetOf(permissions.DocsPublish)
	require.NoError(t, store.Roles.Create(ctx, &roles.Role{ID: "role-publisher", WorkspaceID: "workspace-default", Name: "Publisher",
		Permissions: permissions.SetOf(permissions.DocsRead, permissions.DocsWrite, permissions.DocsPublish), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-erin", WorkspaceID: "workspace-default", RoleID: "role-publisher", CreatedAt: now}))
	require.NoError(t, store.Access.SetRole(ctx, "project", "project-general", "role-publisher", permissions.SetOf(permissions.ProjectsOpen), nil))
	session, err := svc.authSvc.CreateSession(ctx, "u-erin")
	require.NoError(t, err)

	open := createDoc(t, h, ownerToken, `{"project_id":"project-general","title":"Open spec","body":"fine to share"}`)
	closed := createDoc(t, h, ownerToken, `{"project_id":"project-general","title":"Board memo","body":"not to share"}`)
	require.NoError(t, store.Access.SetRole(ctx, "doc", closed.ID, "role-publisher", nil, publish))
	require.Equal(t, http.StatusCreated, callAPI(t, h, http.MethodPost, "/api/docs/"+open.ID+"/share-links", session, `{}`).Code, "the project grants Publish")
	rec := callAPI(t, h, http.MethodPost, "/api/docs/"+closed.ID+"/share-links", session, `{}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	rec = callAPI(t, h, http.MethodPost, "/api/docs/"+closed.ID+"/share-links", ownerSession(t, svc), `{}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	link := mustJSON[docs.CreatedShareLink](t, rec)
	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, "/api/docs/"+closed.ID+"/share-links/"+link.ID+"/revoke", session, "").Code)

	rec = callAPI(t, h, http.MethodPost, "/api/docs/folders", ownerToken, `{"project_id":"project-general","name":"Board"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	folder := mustJSON[docs.Folder](t, rec)
	require.NoError(t, store.Access.SetRole(ctx, "folder", folder.ID, "role-publisher", nil, publish))
	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+folder.ID+"/publication", session, `{}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

func ownerSession(t *testing.T, svc *coreServices) string {
	t.Helper()
	s, err := svc.authSvc.CreateSession(t.Context(), "u-alice")
	require.NoError(t, err)
	return s
}
