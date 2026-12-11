package docs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// memLinks keeps share links by their hash beside a fakeRepo's docs, as storage does.
type memLinks struct {
	// fail, when set, is every call's error, as a store that can't be reached answers.
	fail    error
	repo    *fakeRepo
	byHash  map[string]*ShareLink
	events  []eventbus.OutboxEvent
	touches int
}

func (m *memLinks) CreateShareLink(_ context.Context, l *ShareLink, hash []byte, evts ...eventbus.OutboxEvent) error {
	if m.fail != nil {
		return m.fail
	}
	c := *l
	m.byHash[string(hash)] = &c
	m.events = append(m.events, evts...)
	return nil
}

func (m *memLinks) ShareLinks(_ context.Context, docID string, now time.Time, limit int) ([]*ShareLink, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	var out []*ShareLink
	for _, l := range m.byHash {
		if l.DocID == docID && l.ExpiresAt.After(now) && len(out) < limit {
			out = append(out, l)
		}
	}
	return out, nil
}

func (m *memLinks) DeleteShareLink(_ context.Context, docID, id string, evts ...eventbus.OutboxEvent) (bool, error) {
	if m.fail != nil {
		return false, m.fail
	}
	for h, l := range m.byHash {
		if l.ID == id && l.DocID == docID {
			delete(m.byHash, h)
			m.events = append(m.events, evts...)
			return true, nil
		}
	}
	return false, nil
}

func (m *memLinks) SharedDoc(_ context.Context, hash []byte, now time.Time) (*SharedDoc, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	l, ok := m.byHash[string(hash)]
	if !ok || !l.ExpiresAt.After(now) {
		return nil, apperrs.ErrNotFound
	}
	d := m.repo.docs[l.DocID]
	if d == nil || d.Archived {
		return nil, apperrs.ErrNotFound
	}
	return &SharedDoc{LinkID: l.ID, LastUsedOn: l.LastUsedOn, Doc: &Doc{ID: d.ID, Title: d.Title, FolderID: d.FolderID, Version: d.Version}}, nil
}

func (m *memLinks) TouchShareLink(_ context.Context, id, day string) error {
	if m.fail != nil {
		return m.fail
	}
	m.touches++
	for _, l := range m.byHash {
		if l.ID == id {
			l.LastUsedOn = day
		}
	}
	return nil
}

// sharing is publishing's project with share links kept in memory; the memo links the private Board memo and shows an
// image, mentions alice, and holds an html-page block.
func sharing(t *testing.T, allow ...permissions.Action) (*Service, *fakeRepo, *memLinks) {
	t.Helper()
	s, repo, _ := publishing(t, allow...)
	repo.docs["d-spec"] = &Doc{ID: "d-spec", ProjectID: "project-1", FolderID: "main-project-1", Title: "Acme spec", Version: 1, UpdatedAt: fixedNow,
		Body: `{"type":"doc","content":[{"type":"paragraph","content":[` +
			`{"type":"text","text":"Ship in May. "},` +
			`{"type":"text","text":"See the memo","marks":[{"type":"link","attrs":{"href":"https://nexul.example.com/acme/docs/WEB/0199c0de-0000-7000-8000-00000000d0c5"}}]},` +
			`{"type":"mention","attrs":{"type":"user","id":"u-alice","label":"alice"}},` +
			`{"type":"image","attrs":{"src":"/api/attachments/0199c0de-0000-7000-8000-0000000000f4"}}]}]}`}
	links := &memLinks{repo: repo, byHash: map[string]*ShareLink{}}
	s.publishing.Links = links
	return s, repo, links
}

// Making a doc public by link is a person's own act on their own browser session, holding docs:publish: no token,
// agent's grant, view-as or MCP call may, and every link expires within a year.
func TestCreateShareLink_RefusesAnythingButAPublisherOnTheirOwnSession(t *testing.T) {
	session := identity.Actor{ID: "user-1", Session: true}
	refused := map[string]context.Context{
		"a personal access or run token": testCtx(),
		"an integration token's scopes":  identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Scopes: []string{"docs:read", "docs:publish"}}),
		"an automation":                  identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Automation: &identity.AutomationRef{ID: "a-1"}}),
		"an agent's sign-in grant":       identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Session: true, Grant: "acme-agent"}),
		"viewing as someone":             identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Session: true, Viewer: &identity.ViewerRef{ID: "admin"}}),
		"an MCP call on a session":       withViaMCP(identity.WithActor(context.Background(), session)),
		"no person at all":               context.Background(),
	}
	for name, ctx := range refused {
		t.Run(name, func(t *testing.T) {
			s, _, links := sharing(t)
			_, err := s.CreateShareLink(identitytest.OwnDevice(ctx), "d-spec", 0)
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			assert.Empty(t, links.byHash)
		})
	}

	writer, _, links := sharing(t)
	writer.access = fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}, projectAllow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}}
	_, err := writer.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "docs:write is not docs:publish")
	assert.Empty(t, links.byHash)

	s, repo, _ := sharing(t)
	for _, days := range []int{-1, MaxShareDays + 1} {
		_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", days)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	}
	repo.docs["d-memo"].Archived = true
	_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-memo", 0)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an archived doc is restored first")
	for range maxLiveLinks {
		_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-upgrade", 1)
		require.NoError(t, err)
	}
	_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-upgrade", 1)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a doc holds at most twenty live links")
}

// A link's secret is 256 random bits shown once: storage keeps only its hash, the list and the event never carry it,
// it expires in 30 days unless chosen, and revoking it, or a link nobody made, answers exactly as a missing page.
func TestShareLink_ShowsTheDocOnceAndOnlyTheDoc(t *testing.T) {
	s, _, links := sharing(t)
	l, err := s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.NoError(t, err)
	token := strings.TrimSuffix(strings.TrimPrefix(l.URL, "https://nexul.example.com/pub/"), "/")
	require.Regexp(t, `^[A-Za-z0-9_-]{43}$`, token)
	hash := sha256.Sum256([]byte(token))
	require.Contains(t, links.byHash, string(hash[:]), "only the secret's hash is kept")
	assert.Equal(t, fixedNow.AddDate(0, 0, ShareDays), l.ExpiresAt)
	listed, err := s.ShareLinks(testCtx(), "d-spec")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Len(t, links.events, 1)

	st, err := s.PublicSite(context.Background(), token)
	require.NoError(t, err)
	assert.True(t, st.Link)
	assert.False(t, st.Indexable)
	_, err = s.PublicSite(context.Background(), token)
	require.NoError(t, err)
	assert.Equal(t, 1, links.touches, "the last-used day is written once a day, not once a read")

	p, err := s.PublicPage(context.Background(), st, "d-spec")
	require.NoError(t, err)
	assert.Contains(t, p.Markdown, "Ship in May.")
	assert.Contains(t, p.Markdown, "See the memo")
	for _, leak := range []string{"0199c0de-0000-7000-8000-00000000d0c5", "alice", "/files/", "attachments"} {
		assert.NotContains(t, p.Markdown, leak)
	}
	_, err = s.PublicPage(context.Background(), st, "d-upgrade")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a link opens its own doc only")
	_, err = s.PublicFile(context.Background(), st, "d-spec", "0199c0de-0000-7000-8000-0000000000f4")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a link serves no files, not even the doc's own")
	_, err = s.SearchPublic(context.Background(), st, "ship")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.ErrorIs(t, s.RevokeShareLink(sessionCtx(), "d-spec", "no-such-link"), apperrs.ErrNotFound)
	require.NoError(t, s.RevokeShareLink(sessionCtx(), "d-spec", l.ID))
	for _, gone := range []string{token, strings.Repeat("A", 43), "short"} {
		_, err = s.PublicSite(context.Background(), gone)
		require.ErrorIs(t, err, apperrs.ErrNotFound, gone)
	}
}

// Revoking takes docs:publish, and so does bringing back a doc whose live link would open it again.
func TestShareLink_RevokeAndRestoreTakeDocsPublish(t *testing.T) {
	s, repo, links := sharing(t)
	l, err := s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.NoError(t, err)
	repo.docs["d-spec"].Archived = true

	writer, _, _ := sharing(t)
	writer.access = fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}, projectAllow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}}
	writer.repo, writer.publishing.Links = repo, links
	require.ErrorIs(t, writer.RevokeShareLink(testCtx(), "d-spec", l.ID), apperrs.ErrForbidden)
	_, err = writer.Restore(testCtx(), "d-spec")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "restoring revives the link")
	scoped := identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Scopes: []string{"docs:read", "docs:write"}})
	_, err = s.Restore(scoped, "d-spec")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token without the docs:publish scope can't")

	_, err = s.Restore(testCtx(), "d-spec")
	require.NoError(t, err)
	require.NoError(t, s.RevokeShareLink(testCtx(), "d-spec", l.ID))
	_, err = s.Archive(testCtx(), "d-spec")
	require.NoError(t, err)
	_, err = writer.Restore(testCtx(), "d-spec")
	require.NoError(t, err, "with no live link a restore publishes nothing")
}

// A store that fails surfaces as an error from every share link path, never as a link made, a list that looks empty,
// a revoke that looks done, a restore let through, or a stranger's 404 that hides the outage.
func TestShareLinks_AFailingStoreIsAnError(t *testing.T) {
	s, repo, links := sharing(t)
	l, err := s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.NoError(t, err)
	token := strings.TrimSuffix(strings.TrimPrefix(l.URL, "https://nexul.example.com/pub/"), "/")
	repo.docs["d-memo"].Archived = true
	down := errors.New("database is locked")
	links.fail = down

	_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.ErrorIs(t, err, down)
	_, err = s.ShareLinks(testCtx(), "d-spec")
	require.ErrorIs(t, err, down)
	require.ErrorIs(t, s.RevokeShareLink(testCtx(), "d-spec", l.ID), down)
	_, err = s.Restore(testCtx(), "d-memo")
	require.ErrorIs(t, err, down)
	_, err = s.PublicSite(context.Background(), token)
	require.ErrorIs(t, err, down)
	require.NotErrorIs(t, err, apperrs.ErrNotFound)

	none := newTestService(newFakeRepo())
	_, err = none.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an instance without share links wired makes none")
	_, err = none.PublicSite(context.Background(), token)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// Agents see a doc's live links in doc_get, without the link, and revoke one with doc_update; none can mint one.
func TestShareLinks_OverMCP(t *testing.T) {
	s, _, links := sharing(t)
	l, err := s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.NoError(t, err)

	out, err := callTool(testCtx(), t, s, "doc_get", `{"id":"d-spec"}`)
	require.NoError(t, err)
	got := out.(docResult).ShareLinks
	require.Len(t, got, 1)
	assert.Equal(t, l.ID, got[0].ID)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "/pub/", "doc_get never carries the link")

	_, err = callTool(testCtx(), t, s, "doc_update", `{"id":"d-spec","revoke_share_link":"no-such-link"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = callTool(testCtx(), t, s, "doc_update", `{"id":"d-spec","title":"Acme spec v2","revoke_share_link":"no-such-link"}`)
	var partial *mcptool.PartialError
	require.ErrorAs(t, err, &partial, "the title saved before the revoke failed")
	assert.Equal(t, []string{"title"}, partial.Applied)
	_, err = callTool(testCtx(), t, s, "doc_update", `{"id":"d-spec","revoke_share_link":"`+l.ID+`"}`)
	require.NoError(t, err)
	assert.Empty(t, links.byHash)
}

// Publish denied on the doc itself, by a rule on it, refuses making, revoking and reviving its links, though the
// caller's role holds Publish in the project.
func TestShareLink_ADenyOnTheDocRefusesPublish(t *testing.T) {
	s, repo, links := sharing(t)
	l, err := s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.NoError(t, err)
	repo.docs["d-spec"].Archived = true
	denied := fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}}
	require.NoError(t, denied.RequireProject(context.Background(), "project-1", permissions.DocsPublish), "the project grants Publish")
	s.access = denied

	_, err = s.Restore(testCtx(), "d-spec")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	repo.docs["d-spec"].Archived = false
	_, err = s.CreateShareLink(identitytest.OwnDevice(sessionCtx()), "d-spec", 0)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	require.ErrorIs(t, s.RevokeShareLink(testCtx(), "d-spec", l.ID), apperrs.ErrForbidden)
	assert.Len(t, links.byHash, 1)
}

// What the two adapters decide themselves: the signed-in routes' status codes, a bad body refused, the minted link
// uncached; and a link's page has no search box or page list while a site's llms.txt, search, MCP and files stay shut
// for it, though the page itself answers.
func TestShareLinkHandlers_AnswerAsTheRoutesPromise(t *testing.T) {
	s, _, _ := sharing(t)
	api := NewHandler(s).Routes()
	pub := NewPublicHandler(s, publicweb.NewGate(), slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
	call := func(h http.Handler, actor *identity.Actor, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if actor != nil {
			r = r.WithContext(identity.WithActor(r.Context(), *actor))
		}
		r.RemoteAddr = "203.0.113.9:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	session := &identity.Actor{ID: "user-1", Session: true}
	links := "/api/docs/d-spec/share-links"

	assert.Equal(t, http.StatusBadRequest, call(api, session, http.MethodPost, links, `{"expires_in_days":"soon"}`).Code)
	rec := call(api, session, http.MethodPost, links, `{}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "the one answer that holds the link is never cached")
	var created CreatedShareLink
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.Equal(t, http.StatusOK, call(api, session, http.MethodGet, links, "").Code)

	path := strings.TrimPrefix(created.URL, "https://nexul.example.com")
	page := call(pub, nil, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), `role="search"`)
	assert.NotContains(t, page.Body.String(), `<nav`)
	for _, shut := range []string{"llms.txt", "search?q=ship", "d-spec/files/0199c0de-0000-7000-8000-0000000000f1"} {
		assert.Equal(t, http.StatusNotFound, call(pub, nil, http.MethodGet, path+shut, "").Code, shut)
	}
	assert.Equal(t, http.StatusNotFound, call(pub, nil, http.MethodPost, path+"mcp", `{}`).Code)

	assert.Equal(t, http.StatusNotFound, call(api, session, http.MethodPost, links+"/no-such-link/revoke", "").Code)
	assert.Equal(t, http.StatusNoContent, call(api, session, http.MethodPost, links+"/"+created.ID+"/revoke", "").Code)
}
