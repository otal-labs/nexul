package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/integrations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// signedInEditor is dana, in project-general with a role that writes, clones and deletes docs but cannot publish them.
func signedInEditor(t *testing.T, store *storage.Store, svc *coreServices) string {
	t.Helper()
	ctx := t.Context()
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-dana", Provider: auth.ProviderGitHub, ProviderUserID: "dana", Login: "dana"})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, store.Roles.Create(ctx, &roles.Role{ID: "role-editor", WorkspaceID: "workspace-default", Name: "Editor", Permissions: permissions.SetOf(permissions.DocsRead, permissions.DocsWrite, permissions.DocsClone, permissions.DocsDelete), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-dana", WorkspaceID: "workspace-default", RoleID: "role-editor", CreatedAt: now}))
	require.NoError(t, store.Access.SetRole(ctx, "project", "project-general", "role-editor", permissions.SetOf(permissions.ProjectsOpen), nil))
	raw, _, err := svc.authSvc.MintPAT(ctx, "u-dana", "editor")
	require.NoError(t, err)
	return raw
}

// visit is a stranger's request: no token, no cookie.
func visit(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), rec.Body.String())
	return v
}

func mcpCall(tool, args string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

// A folder published through the real router: only docs:publish publishes it, and never the default folder; a
// stranger reads its docs as pages, markdown, llms.txt, search and MCP, and nothing outside it, not even a link to a
// private doc or a file the page doesn't show; unpublishing answers 404 on the very next request, and publishing again
// gives a new address.
func TestPublicDocs_ThroughTheRouter(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	editor := signedInEditor(t, store, svc)

	rec := callAPI(t, h, http.MethodPost, "/api/docs/folders", owner, `{"project_id":"project-general","name":"Guides"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	folder := mustJSON[docs.Folder](t, rec)
	main := callAPI(t, h, http.MethodGet, "/api/docs/folders?project_id=project-general", owner, "")
	mainID := mustJSON[[]docs.Folder](t, main)[0].ID

	private := createDoc(t, h, owner, `{"project_id":"project-general","title":"Secret roadmap","body":"hidden plans"}`)
	file := uploadFile(t, svc, private.ID)
	body := `{"type":"doc","content":[{"type":"paragraph","content":[` +
		`{"type":"text","text":"Read the roadmap","marks":[{"type":"link","attrs":{"href":"/docs/` + private.ID + `"}}]},` +
		`{"type":"mention","attrs":{"type":"doc","id":"` + private.ID + `","label":"Secret roadmap"}},` +
		`{"type":"mention","attrs":{"type":"doc","id":"` + private.ID + `","label":"Stallion acquisition"}},` +
		`{"type":"text","text":" before installing."}]}]}`
	install := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+folder.ID+`","title":"Install","body":`+jsonString(body)+`}`)
	upgradeDoc := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+folder.ID+`","title":"Upgrade","body":"Back up first."}`)
	own := uploadFile(t, svc, upgradeDoc.ID)
	rec = callAPI(t, h, http.MethodPut, "/api/docs/"+upgradeDoc.ID, owner, `{"title":"Upgrade","body":"Back up first, then upgrade.\n\n![a](/api/attachments/`+own+`)\n\n![b](/api/attachments/`+file+`)"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+folder.ID+"/publication", editor, `{}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, "docs:write is not docs:publish: %s", rec.Body.String())
	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+mainID+"/publication", owner, `{}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "the default folder takes every new doc: %s", rec.Body.String())

	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+folder.ID+"/publication", owner, `{}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	published := mustJSON[docs.Folder](t, rec)
	require.NotNil(t, published.Public)
	site := "/pub/" + published.Public.Site + "/"

	page := visit(h, http.MethodGet, site+install.ID, "")
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	assert.Contains(t, page.Body.String(), "Read the roadmap")
	assert.NotContains(t, page.Body.String(), private.ID, "a link to a private doc is plain text")
	assert.NotContains(t, page.Body.String(), "Secret roadmap")
	assert.Contains(t, page.Body.String(), `content="noindex, nofollow"`)
	assert.Equal(t, "no-store", page.Header().Get("Cache-Control"))
	assert.Empty(t, page.Header().Get("Set-Cookie"))

	md := visit(h, http.MethodGet, site+install.ID+".md", "")
	require.Equal(t, http.StatusOK, md.Code)
	assert.True(t, strings.HasPrefix(md.Body.String(), "# Install\n"), md.Body.String())
	llms := visit(h, http.MethodGet, site+"llms.txt", "")
	assert.Contains(t, llms.Body.String(), "[Install]")
	assert.Contains(t, llms.Body.String(), "[Upgrade]")
	assert.NotContains(t, llms.Body.String(), "Secret roadmap", "a list shows no summary, whose mention labels name private docs")
	assert.NotContains(t, visit(h, http.MethodGet, site, "").Body.String(), "Secret roadmap")
	search := visit(h, http.MethodGet, site+"search?q=plans", "")
	assert.NotContains(t, search.Body.String(), "Secret roadmap", "search reaches only the site's docs")
	assert.Contains(t, visit(h, http.MethodGet, site+"search?q=installing", "").Body.String(), `class="listing"`)
	assert.NotContains(t, visit(h, http.MethodGet, site+"search?q=secret", "").Body.String(), `class="listing"`, "a private doc's title in a mention never makes a hit")
	assert.NotContains(t, visit(h, http.MethodGet, site+"search?q=stall", "").Body.String(), `class="listing"`,
		"the index prefix-matches the private label Stallion; the page's own text holds stall only inside installing")
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+private.ID, "").Code, "a doc outside the folder is no page")
	upgrade := mustJSON[struct {
		Result struct {
			StructuredContent struct {
				Pages []struct{ ID, Title string } `json:"pages"`
			} `json:"structuredContent"`
		} `json:"result"`
	}](t, visit(h, http.MethodPost, site+"mcp", mcpCall("search_pages", `{"query":"upgrade"}`))).Result.StructuredContent.Pages
	require.Len(t, upgrade, 1)
	assert.Equal(t, http.StatusOK, visit(h, http.MethodGet, site+upgrade[0].ID+"/files/"+own, "").Code, "the page's own file")
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+upgrade[0].ID+"/files/"+file, "").Code, "a file the page shows but another doc owns is not served")
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+install.ID+"/files/"+own, "").Code, "a file the page doesn't show is not served")

	got := visit(h, http.MethodPost, site+"mcp", mcpCall("get_page", `{"id":"`+private.ID+`"}`))
	assert.Contains(t, got.Body.String(), `"isError":true`, "MCP reads only the site's pages: %s", got.Body.String())
	tools := visit(h, http.MethodPost, site+"mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	for _, name := range []string{"list_pages", "get_page", "search_pages"} {
		assert.Contains(t, tools.Body.String(), `"name":"`+name+`"`)
	}
	assert.Equal(t, 3, strings.Count(tools.Body.String(), `"readOnlyHint":true`), "every public tool only reads")

	batch := "[" + mcpCall("get_page", `{"id":"`+install.ID+`"}`) + "," + mcpCall("get_page", `{"id":"`+upgradeDoc.ID+`"}`) + "]"
	rec = visit(h, http.MethodPost, site+"mcp", batch)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a batch would read many pages for one count of the limit")
	assert.NotContains(t, rec.Body.String(), "Back up first")
	one := visit(h, http.MethodPost, site+"mcp", mcpCall("get_page", `{"id":"`+upgradeDoc.ID+`"}`)).Body.String()
	assert.Equal(t, 1, strings.Count(one, "Back up first"), "a page goes out once, not as text and structured content: %s", one)

	archivedAt := time.Now()
	require.NoError(t, store.Workspaces.SetArchived(t.Context(), "workspace-default", &archivedAt, archivedAt))
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+install.ID, "").Code, "an archived workspace's sites are down")
	require.NoError(t, store.Workspaces.SetArchived(t.Context(), "workspace-default", nil, time.Now()))
	assert.Equal(t, http.StatusOK, visit(h, http.MethodGet, site+install.ID, "").Code, "and up again once it is restored")

	rec = callAPI(t, h, http.MethodDelete, "/api/docs/folders/"+folder.ID+"/publication", owner, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, path := range []string{site, site + install.ID, site + install.ID + ".md", site + "llms.txt"} {
		assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, path, "").Code, path)
	}
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodPost, site+"mcp", mcpCall("list_pages", `{}`)).Code)

	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+folder.ID+"/publication", owner, `{"indexable":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	again := mustJSON[docs.Folder](t, rec)
	assert.NotEqual(t, published.Public.Site, again.Public.Site, "an old link never comes back")
	index := visit(h, http.MethodGet, "/pub/"+again.Public.Site+"/", "")
	assert.NotContains(t, index.Body.String(), "noindex", "the publisher turned indexing on")
}

// Every way a doc lands in a published folder takes docs:publish, and a delete never moves docs into one: an editor who
// writes docs but can't publish is refused creating, moving, cloning or restoring a doc there, deleting a folder inside
// a published one moves its docs to the default folder, and a stranger reads none of them.
func TestPublicDocs_NoDocBecomesPublicWithoutDocsPublish(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	editor := signedInEditor(t, store, svc)
	newFolder := func(name, parent string) docs.Folder {
		rec := callAPI(t, h, http.MethodPost, "/api/docs/folders", owner, `{"project_id":"project-general","name":"`+name+`","parent_id":"`+parent+`"}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		return mustJSON[docs.Folder](t, rec)
	}
	guides := newFolder("Guides", "")
	drafts := newFolder("Drafts", guides.ID)
	memo := createDoc(t, h, owner, `{"project_id":"project-general","title":"Board memo","body":"private memo"}`)
	draft := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+drafts.ID+`","title":"Draft pricing","body":"not yet"}`)
	shown := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+guides.ID+`","title":"Install","body":"steps"}`)
	retired := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+guides.ID+`","title":"Old setup","body":"retired steps"}`)
	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPost, "/api/docs/"+retired.ID+"/archive", owner, "").Code)
	rec := callAPI(t, h, http.MethodPut, "/api/docs/folders/"+guides.ID+"/publication", owner, `{}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	site := "/pub/" + mustJSON[docs.Folder](t, rec).Public.Site + "/"

	// The tokens are the Owner's, who may publish: their scopes, not their creator, must stop them.
	asOwner := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"})
	scopes := []string{"docs:read", "docs:write", "docs:clone"}
	integration, _, _, err := svc.integrationsSvc.Install(identitytest.OwnDevice(signedIn("u-alice")), "u-alice", "writer", integrations.TrustCommunity, "https://example.com/hook",
		[]integrations.Scope{"docs:read", "docs:write", "docs:clone"})
	require.NoError(t, err)
	writer, automation, err := svc.automationsSvc.Create(asOwner, "u-alice", "workspace-default", "Doc writer", scopes)
	require.NoError(t, err)
	_, err = svc.automationsSvc.SetEnabled(asOwner, "u-alice", writer.ID, true)
	require.NoError(t, err)
	for who, token := range map[string]string{"editor": editor, "integration token": integration, "automation token": automation} {
		for name, call := range map[string]func() *httptest.ResponseRecorder{
			"move": func() *httptest.ResponseRecorder {
				return callAPI(t, h, http.MethodPost, "/api/docs/"+memo.ID+"/move", token, `{"folder_id":"`+guides.ID+`"}`)
			},
			"create": func() *httptest.ResponseRecorder {
				return callAPI(t, h, http.MethodPost, "/api/docs", token, `{"project_id":"project-general","folder_id":"`+guides.ID+`","title":"Leak","body":"x"}`)
			},
			"clone": func() *httptest.ResponseRecorder {
				return callAPI(t, h, http.MethodPost, "/api/docs/"+shown.ID+"/clone", token, `{}`)
			},
			"restore": func() *httptest.ResponseRecorder {
				return callAPI(t, h, http.MethodPost, "/api/docs/"+retired.ID+"/restore", token, "")
			},
		} {
			rec := call()
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s: %s", who, name, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "published as a public site", "%s %s", who, name)
		}
	}
	// A doc in the trash is gone from its site, and taking it out into the published folder publishes it again.
	require.Equal(t, http.StatusNoContent, callAPI(t, h, http.MethodDelete, "/api/docs/"+shown.ID, owner, "").Code)
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+shown.ID+".md", "").Code, "a trashed page is not served")
	assert.NotContains(t, visit(h, http.MethodGet, site+"llms.txt", "").Body.String(), shown.ID, "nor listed")
	assert.NotContains(t, visit(h, http.MethodGet, site+"search?q=steps", "").Body.String(), `class="listing"`, "nor searched")
	rec = callAPI(t, h, http.MethodPost, "/api/docs/trash/"+shown.ID+"/restore", editor, "")
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "published as a public site")

	// A shipped automation has no person behind it, so no access rule answers for it: it never publishes.
	shipped := identity.WithActor(t.Context(), identity.Actor{Automation: &identity.AutomationRef{ID: "default-pr-opened", WorkspaceID: "workspace-default"}})
	_, err = svc.docsSvc.MoveToFolder(shipped, memo.ID, guides.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = svc.docsSvc.CreateInFolder(shipped, "project-general", guides.ID, "Leak", "x")
	require.Error(t, err)
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+memo.ID+".md", "").Code)
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+retired.ID+".md", "").Code)
	assert.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPost, "/api/docs/"+memo.ID+"/move", owner, `{"folder_id":"`+drafts.ID+`"}`).Code,
		"a folder inside a published one is private, so moving into it takes only docs:write")

	require.Equal(t, http.StatusNoContent, callAPI(t, h, http.MethodDelete, "/api/docs/folders/"+drafts.ID, editor, "").Code)
	for _, id := range []string{draft.ID, memo.ID} {
		assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+id+".md", "").Code, "a deleted folder's docs never land in the published parent")
		got := mustJSON[docs.Doc](t, callAPI(t, h, http.MethodGet, "/api/docs/"+id, owner, ""))
		assert.NotEqual(t, guides.ID, got.FolderID)
	}
}

// A reader loading a page with eight images gets all eight: the requests over the at-once ceiling wait for a place
// instead of being refused.
func TestPublicDocs_APageLoadsAllItsImages(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	rec := callAPI(t, h, http.MethodPost, "/api/docs/folders", owner, `{"project_id":"project-general","name":"Guides"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	guides := mustJSON[docs.Folder](t, rec)
	gallery := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+guides.ID+`","title":"Gallery","body":"soon"}`)
	img := bytes.Repeat([]byte("\x89PNG\r\n\x1a\n0123456789abcdef"), 300<<10/24)
	body := "Shots."
	var files []string
	for i := range 8 {
		a, err := svc.attachmentsSvc.Upload(identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"}), attachments.Owner{DocID: gallery.ID}, fmt.Sprintf("shot%d.png", i), img)
		require.NoError(t, err)
		files = append(files, a.ID)
		body += "\n\n![s](/api/attachments/" + a.ID + ")"
	}
	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodPut, "/api/docs/"+gallery.ID, owner, `{"title":"Gallery","body":`+jsonString(body)+`}`).Code)
	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+guides.ID+"/publication", owner, `{}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	site := "/pub/" + mustJSON[docs.Folder](t, rec).Public.Site + "/"

	refused := 0
	var mu sync.Mutex
	for load := range 10 {
		addr := fmt.Sprintf("198.51.100.%d:1", load+1)
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for _, f := range files {
			wg.Go(func() {
				<-gate
				req := httptest.NewRequest(http.MethodGet, site+gallery.ID+"/files/"+f, nil)
				req.RemoteAddr = addr
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					mu.Lock()
					refused++
					mu.Unlock()
				}
			})
		}
		close(gate)
		wg.Wait()
	}
	assert.Zero(t, refused, "every image of every load is served")
}

func createDoc(t *testing.T, h http.Handler, token, body string) docs.Doc {
	t.Helper()
	rec := callAPI(t, h, http.MethodPost, "/api/docs", token, body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return mustJSON[docs.Doc](t, rec)
}

func uploadFile(t *testing.T, svc *coreServices, docID string) string {
	t.Helper()
	a, err := svc.attachmentsSvc.Upload(identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"}), attachments.Owner{DocID: docID}, "shot.png", []byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, err)
	return a.ID
}

func jsonString(s string) string {
	b, _ := json.Marshal(s) //nolint:errcheck // marshalling plain test values cannot fail
	return string(b)
}

// A published doc with a drawing: the stranger gets the drawing's image on the page, its markdown copy, llms.txt and
// the MCP page read, but never the scene file the editor reopens, neither its id in the image's title nor its bytes.
func TestPublicDocs_ADrawingShowsWithoutItsScene(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	rec := callAPI(t, h, http.MethodPost, "/api/docs/folders", owner, `{"project_id":"project-general","name":"Guides"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	folder := mustJSON[docs.Folder](t, rec)
	doc := createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+folder.ID+`","title":"Flow","body":"Before."}`)
	png := uploadFile(t, svc, doc.ID)
	scene := uploadFile(t, svc, doc.ID)
	rec = callAPI(t, h, http.MethodPut, "/api/docs/"+doc.ID, owner, `{"title":"Flow","body":`+
		jsonString("Before.\n\n![Drawing](/api/attachments/"+png+` "drawing:/api/attachments/`+scene+`")`)+`}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = callAPI(t, h, http.MethodPut, "/api/docs/folders/"+folder.ID+"/publication", owner, `{}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	site := "/pub/" + mustJSON[docs.Folder](t, rec).Public.Site + "/"

	page := visit(h, http.MethodGet, site+doc.ID, "")
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "/files/"+png, "the drawing itself shows")
	reads := map[string]string{
		"page":     page.Body.String(),
		"markdown": visit(h, http.MethodGet, site+doc.ID+".md", "").Body.String(),
		"llms.txt": visit(h, http.MethodGet, site+"llms.txt", "").Body.String(),
		"get_page": visit(h, http.MethodPost, site+"mcp", mcpCall("get_page", `{"id":"`+doc.ID+`"}`)).Body.String(),
	}
	for name, body := range reads {
		assert.NotContains(t, body, scene, "%s names the scene file", name)
		assert.NotContains(t, body, "drawing:", name)
	}
	assert.Contains(t, reads["get_page"], "/files/"+png)
	assert.Equal(t, http.StatusOK, visit(h, http.MethodGet, site+doc.ID+"/files/"+png, "").Code)
	assert.Equal(t, http.StatusNotFound, visit(h, http.MethodGet, site+doc.ID+"/files/"+scene, "").Code, "nothing public names the scene, so it is not served")
}
