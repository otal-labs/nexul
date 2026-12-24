package docs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// memPublications keeps publications beside a fakeRepo's folders and docs, as storage does.
type memPublications struct {
	repo   *fakeRepo
	byID   map[string]*Publication
	events []eventbus.OutboxEvent
}

func (m *memPublications) Publications(context.Context, string) (map[string]*Publication, error) {
	out := map[string]*Publication{}
	for id, p := range m.byID {
		c := *p
		out[id] = &c
	}
	return out, nil
}

func (m *memPublications) PublicationBySite(_ context.Context, site string) (*Publication, error) {
	for _, p := range m.byID {
		if p.Site == site {
			c := *p
			c.FolderName = "Guides"
			return &c, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (m *memPublications) SavePublication(_ context.Context, p *Publication, evts ...eventbus.OutboxEvent) error {
	m.byID[p.FolderID] = p
	m.events = append(m.events, evts...)
	return nil
}

func (m *memPublications) DocIsPublic(context.Context, string, time.Time) (bool, error) {
	return false, nil
}

func (m *memPublications) DeletePublication(_ context.Context, folderID string, evts ...eventbus.OutboxEvent) error {
	delete(m.byID, folderID)
	m.events = append(m.events, evts...)
	return nil
}

func (m *memPublications) inFolder(folderID string) []*Doc {
	var out []*Doc
	for _, d := range m.repo.docs {
		if d.FolderID == folderID && !d.Archived {
			out = append(out, d)
		}
	}
	return out
}

func (m *memPublications) PublishedDocs(_ context.Context, folderID string, _ int) ([]*Doc, error) {
	return m.inFolder(folderID), nil
}

func (m *memPublications) PublishedBodies(_ context.Context, folderID string, ids []string) ([]*Doc, error) {
	var out []*Doc
	for _, d := range m.inFolder(folderID) {
		if slices.Contains(ids, d.ID) {
			out = append(out, d)
		}
	}
	return out, nil
}

// publishing is a project with a Guides folder, two docs in it and a private one in Main, on a service whose access
// grants allow in the project.
func publishing(t *testing.T, allow ...permissions.Action) (*Service, *fakeRepo, *memPublications) {
	t.Helper()
	repo := newFakeRepo()
	repo.ensureDefault("project-1")
	repo.folders = append(repo.folders, &Folder{ID: "f-guides", ProjectID: "project-1", Name: "Guides"}, &Folder{ID: "f-drafts", ProjectID: "project-1", ParentID: "f-guides", Name: "Drafts"})
	repo.docs["d-install"] = &Doc{ID: "d-install", ProjectID: "project-1", FolderID: "f-guides", Title: "Install", Version: 1, UpdatedAt: fixedNow,
		Body: `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Steps"}]},{"type":"paragraph","content":[{"type":"text","text":"Run the installer. "},{"type":"image","attrs":{"src":"/api/attachments/0199c0de-0000-7000-8000-0000000000f1"}},{"type":"image","attrs":{"src":"/api/attachments/0199c0de-0000-7000-8000-0000000000f3"}}]}]}`}
	repo.docs["d-upgrade"] = &Doc{ID: "d-upgrade", ProjectID: "project-1", FolderID: "f-guides", Title: "Upgrade", Version: 1, UpdatedAt: fixedNow, Body: "Back up first."}
	repo.docs["d-memo"] = &Doc{ID: "d-memo", ProjectID: "project-1", FolderID: "main-project-1", Title: "Board memo", Version: 1, UpdatedAt: fixedNow, Body: "private memo"}
	repo.docs["d-draft"] = &Doc{ID: "d-draft", ProjectID: "project-1", FolderID: "f-drafts", Title: "Draft", Version: 1, UpdatedAt: fixedNow, Body: "not yet"}
	pubs := &memPublications{repo: repo, byID: map[string]*Publication{}}
	s := NewService(repo, fakeAccess{can: true, projectAllow: allow}, nil)
	s.now = func() time.Time { return fixedNow }
	s.SetPublishing(Publishing{Repo: pubs, Files: files{}, InstanceURL: func(context.Context) (string, error) { return "https://nexul.example.com", nil }})
	return s, repo, pubs
}

// files is the attachments a published page may show: a PNG and an SVG owned by d-install, one by the private memo, one
// by the shared spec.
type files struct{}

func (files) PublicFile(_ context.Context, id string) (*PublicFile, error) {
	switch id {
	case "0199c0de-0000-7000-8000-0000000000f1":
		return &PublicFile{DocID: "d-install", Name: "shot.png", ContentType: "image/png", Data: []byte("png")}, nil
	case "0199c0de-0000-7000-8000-0000000000f3":
		return &PublicFile{DocID: "d-install", Name: "diagram.svg", ContentType: "image/svg+xml", Data: []byte("<svg/>")}, nil
	case "0199c0de-0000-7000-8000-0000000000f4":
		return &PublicFile{DocID: "d-spec", Name: "spec.png", ContentType: "image/png", Data: []byte("png")}, nil
	case "0199c0de-0000-7000-8000-0000000000f2":
		return &PublicFile{DocID: "d-memo", Name: "memo.pdf", ContentType: "application/pdf", Data: []byte("pdf")}, nil
	}
	return nil, apperrs.ErrNotFound
}

// Publishing takes docs:publish and never the default folder; a second publish keeps the address and sets indexing,
// unpublishing twice writes once, and a publish after an unpublish mints a new address.
func TestPublishFolder_TakesThePermissionAndMintsAFreshAddress(t *testing.T) {
	writer, _, _ := publishing(t, permissions.DocsWrite)
	_, err := writer.PublishFolder(testCtx(), "f-guides", false)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	s, _, pubs := publishing(t)
	_, err = s.PublishFolder(testCtx(), "main-project-1", false)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.PublishFolder(testCtx(), "", false)
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	f, err := s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)
	require.NotNil(t, f.Public)
	first := f.Public.Site
	assert.Len(t, first, 22)
	assert.Equal(t, "https://nexul.example.com/pub/"+first+"/", f.Public.URL)
	f, err = s.PublishFolder(testCtx(), "f-guides", true)
	require.NoError(t, err)
	assert.Equal(t, first, f.Public.Site, "a second publish keeps the address")
	assert.True(t, f.Public.Indexable)

	listed, err := s.ListFolders(testCtx(), "project-1")
	require.NoError(t, err)
	for _, folder := range listed {
		assert.Equal(t, folder.ID == "f-guides", folder.Public != nil, folder.ID)
	}

	f, err = s.UnpublishFolder(testCtx(), "f-guides")
	require.NoError(t, err)
	assert.Nil(t, f.Public)
	written := len(pubs.events)
	_, err = s.UnpublishFolder(testCtx(), "f-guides")
	require.NoError(t, err)
	assert.Len(t, pubs.events, written, "a folder that isn't published is left as it is")
	f, err = s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)
	assert.NotEqual(t, first, f.Public.Site, "an old link never comes back")
}

// A doc enters a published folder only for a person holding docs:publish whose credential, if scoped, holds it too;
// deleting a folder inside one moves its docs to the default folder instead of publishing them.
func TestRequireIntoPublic_GuardsEveryWayIntoAPublishedFolder(t *testing.T) {
	s, repo, _ := publishing(t)
	_, err := s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)

	scoped := identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Scopes: []string{"docs:write"}})
	_, err = s.MoveToFolder(scoped, "d-memo", "f-guides")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "published as a public site")
	_, err = s.CreateInFolder(scoped, "project-1", "f-guides", "Leak", "x")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	nobody := identity.WithActor(context.Background(), identity.Actor{Automation: &identity.AutomationRef{ID: "default-x"}})
	_, err = s.MoveToFolder(nobody, "d-memo", "f-guides")
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	writer, wrepo, wpubs := publishing(t, permissions.DocsWrite)
	wpubs.byID["f-guides"] = &Publication{FolderID: "f-guides", Site: strings.Repeat("A", 22)}
	_, err = writer.MoveToFolder(testCtx(), "d-memo", "f-guides")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "docs:write alone puts nothing on the internet")
	require.NoError(t, writer.DeleteFolder(testCtx(), "f-drafts"))
	assert.Equal(t, "main-project-1", wrepo.docs["d-draft"].FolderID, "a deleted folder's docs never land in a published parent")

	withScope := identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Scopes: []string{"docs:write", "docs:publish"}})
	_, err = s.MoveToFolder(withScope, "d-memo", "f-guides")
	require.NoError(t, err)
	assert.Equal(t, "f-guides", repo.docs["d-memo"].FolderID)
}

// The public routes over a site: pages, markdown, llms.txt, search, a page's own file, and the read-only MCP endpoint,
// each answering only for what the site lists, and not found once it is unpublished.
func TestPublicRoutes_ServeOnlyTheSite(t *testing.T) {
	s, _, _ := publishing(t)
	f, err := s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)
	h := NewPublicHandler(s, publicweb.NewGate(), slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
	n := 0
	call := func(method, path, body string) *httptest.ResponseRecorder {
		n++
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "203.0.113." + strings.Repeat("1", 1+n%2) + ":1"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	site := "/pub/" + f.Public.Site + "/"

	index := call(http.MethodGet, site, "")
	require.Equal(t, http.StatusOK, index.Code)
	assert.Contains(t, index.Body.String(), "Install")
	assert.NotContains(t, index.Body.String(), "Board memo")
	page := call(http.MethodGet, site+"d-install", "")
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `href="#steps"`, "the table of contents")
	assert.Contains(t, page.Body.String(), site+"d-install/files/0199c0de-0000-7000-8000-0000000000f1")
	assert.Equal(t, "noindex, nofollow", page.Header().Get("X-Robots-Tag"))
	md := call(http.MethodGet, site+"d-upgrade.md", "")
	assert.Equal(t, "# Upgrade\n\nBack up first.\n", md.Body.String())
	assert.Contains(t, call(http.MethodGet, site+"llms.txt", "").Body.String(), "[Upgrade](https://nexul.example.com"+site+"d-upgrade.md)")
	assert.Contains(t, call(http.MethodGet, site+"search?q=installer", "").Body.String(), `class="listing"`)
	assert.Contains(t, call(http.MethodGet, site+"search?q=nothing", "").Body.String(), "No page matches")
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, site+"d-memo", "").Code)

	png := call(http.MethodGet, site+"d-install/files/0199c0de-0000-7000-8000-0000000000f1", "")
	assert.Equal(t, http.StatusOK, png.Code)
	assert.True(t, strings.HasPrefix(png.Header().Get("Content-Disposition"), "inline"))
	svg := call(http.MethodGet, site+"d-install/files/0199c0de-0000-7000-8000-0000000000f3", "")
	assert.True(t, strings.HasPrefix(svg.Header().Get("Content-Disposition"), "attachment"), "an SVG can carry script, so it downloads")
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, site+"d-install/files/0199c0de-0000-7000-8000-0000000000f2", "").Code, "not shown by the page")
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, site+"d-install/files/not-an-id", "").Code)

	rpc := func(method, params string) map[string]any {
		w := call(http.MethodPost, site+"mcp", `{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
		return out
	}
	assert.Len(t, rpc("tools/list", `{}`)["result"].(map[string]any)["tools"], 3)
	listed, _ := json.Marshal(rpc("tools/call", `{"name":"list_pages","arguments":{}}`)) //nolint:errcheck // marshalling plain test values cannot fail
	assert.Contains(t, string(listed), "d-upgrade")
	assert.NotContains(t, string(listed), "d-memo")
	got, _ := json.Marshal(rpc("tools/call", `{"name":"get_page","arguments":{"id":"d-upgrade"}}`)) //nolint:errcheck // marshalling plain test values cannot fail
	assert.Contains(t, string(got), "Back up first.")
	missing, _ := json.Marshal(rpc("tools/call", `{"name":"get_page","arguments":{"id":"d-memo"}}`)) //nolint:errcheck // marshalling plain test values cannot fail
	assert.Contains(t, string(missing), "no such page on this site")
	found, _ := json.Marshal(rpc("tools/call", `{"name":"search_pages","arguments":{"query":"back up"}}`)) //nolint:errcheck // marshalling plain test values cannot fail
	assert.Contains(t, string(found), "d-upgrade")
	assert.Equal(t, http.StatusBadRequest, call(http.MethodPost, site+"mcp", `[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`).Code)

	_, err = s.UnpublishFolder(testCtx(), "f-guides")
	require.NoError(t, err)
	for _, path := range []string{site, site + "d-install", site + "d-upgrade.md", site + "llms.txt"} {
		assert.Equal(t, http.StatusNotFound, call(http.MethodGet, path, "").Code, path)
	}
}

// The error quotes the page the address asked for, which can be a token pasted in the wrong place.
func TestPublicRoutes_AFaultIsLoggedWithoutATokenItsAddressHolds(t *testing.T) {
	s, repo, _ := publishing(t)
	f, err := s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)
	repo.getErr = errors.New("database is locked")
	var logs bytes.Buffer
	h := NewPublicHandler(s, publicweb.NewGate(), slog.New(slog.NewTextHandler(&logs, nil))).Routes()
	token := "dat_" + strings.Repeat("a1", 22)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/pub/"+f.Public.Site+"/"+token, nil))
	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, logs.String(), "database is locked")
	assert.NotContains(t, logs.String(), token)
}

// Publish denied on a folder, by a rule on it, refuses publishing that folder and putting a doc into it once it is
// public, though the caller's role holds Publish in the project.
func TestPublishFolder_ADenyOnTheFolderRefusesPublish(t *testing.T) {
	s, _, _ := publishing(t)
	_, err := s.PublishFolder(testCtx(), "f-guides", false)
	require.NoError(t, err)
	s.access = fakeAccess{can: true, deniedFolders: []string{"f-guides"}}

	_, err = s.PublishFolder(testCtx(), "f-guides", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.CreateInFolder(testCtx(), "project-1", "f-guides", "Pricing", "draft")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.MoveToFolder(testCtx(), "d-memo", "f-guides")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.PublishFolder(testCtx(), "f-drafts", false)
	require.NoError(t, err, "a folder without the deny still publishes")
}

// guidesPublished is a project whose Guides folder is published.
type guidesPublished struct{ *siteRepo }

func (guidesPublished) Publications(context.Context, string) (map[string]*Publication, error) {
	return map[string]*Publication{"f-guides": {FolderID: "f-guides"}}, nil
}

// TestFolderPublished_OnlyAPublishedFolder answers what a retrospective asks before writing: the published folder is,
// another folder and the default one are not.
func TestFolderPublished_OnlyAPublishedFolder(t *testing.T) {
	s := newTestService(newFakeRepo())
	s.SetPublishing(Publishing{Repo: guidesPublished{twentyOneGuides()}})
	for folder, want := range map[string]bool{"f-guides": true, "f-drafts": false, "": false} {
		got, err := s.FolderPublished(testCtx(), "project-1", folder)
		require.NoError(t, err)
		assert.Equal(t, want, got, folder)
	}
}
