package deploy_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// publishGate lets every caller read and write stacks, and publish only when it may.
type publishGate struct {
	allowGate
	publish bool
}

func (g publishGate) RequireProject(_ context.Context, _ string, action permissions.Action) error {
	if action == permissions.StacksPublish && !g.publish {
		return apperrs.ErrForbidden
	}
	return nil
}

// countingPages counts the stretch reads a status page makes, the read that grows with what its stacks went through.
type countingPages struct {
	*storage.StatusPagesRepo
	stretchReads int
}

func (c *countingPages) StatusStretches(ctx context.Context, projectID string, since time.Time, limit int) ([]deploy.StatusStretch, error) {
	c.stretchReads++
	return c.StatusPagesRepo.StatusStretches(ctx, projectID, since, limit)
}

type statusRig struct {
	*checkRig
	db    *sql.DB
	pages *countingPages
	owner context.Context
}

func newStatusRig(t *testing.T) *statusRig {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	seedExposedStack(t, store)
	rig := &statusRig{checkRig: newCheckRig(t, store), db: db, pages: &countingPages{StatusPagesRepo: store.StatusPages}}
	rig.svc.SetStatusPages(rig.pages)
	rig.svc.SetGate(publishGate{publish: true})
	rig.owner = identity.WithActor(t.Context(), identity.Actor{ID: "u-owner", Session: true})
	return rig
}

func (r *statusRig) publish(t *testing.T, public bool) *deploy.StatusPage {
	t.Helper()
	p, err := r.svc.SaveStatusPage(identitytest.OwnDevice(r.owner), "project-general", deploy.StatusPageInput{
		Public: public, Title: "Acme status", Stacks: []deploy.StatusPageStack{{StackID: "svc-1", Name: "Acme API"}},
	})
	require.NoError(t, err)
	return p
}

func siteOf(p *deploy.StatusPage) string { return p.URL[strings.LastIndex(p.URL, "/")+1:] }

// read is a stranger's GET of the page, through the gate every public route shares.
func (r *statusRig) read(t *testing.T, site string) (int, string) {
	t.Helper()
	h := deploy.NewStatusPageHandler(r.svc, publicweb.NewGate(), slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, deploy.StatusPath+site, nil)
	req.RemoteAddr = "203.0.113.7:1"
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// TestStatusPage_OnlyAnOwnersWebSessionChangesIt: what strangers read is changed by a person in the web app holding
// stacks:publish, never by a token, a signed-in app, a view-as, a call with no person or an editor of stacks.
func TestStatusPage_OnlyAnOwnersWebSessionChangesIt(t *testing.T) {
	rig := newStatusRig(t)
	in := deploy.StatusPageInput{Public: true, Title: "Acme status", Stacks: []deploy.StatusPageStack{{StackID: "svc-1", Name: "Acme API"}}}
	for name, ctx := range map[string]context.Context{
		"a personal access token": identity.WithActor(t.Context(), identity.Actor{ID: "u-owner"}),
		"a signed-in app":         identity.WithActor(t.Context(), identity.Actor{ID: "u-owner", Session: true, Grant: "acme-agent"}),
		"a view-as":               identity.WithActor(t.Context(), identity.Actor{ID: "u-owner", Session: true, Viewer: &identity.ViewerRef{ID: "u-bob"}}),
		"no person":               t.Context(),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := rig.svc.SaveStatusPage(identitytest.OwnDevice(ctx), "project-general", in)
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			require.ErrorIs(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(ctx), "project-general", "x", "Fixed"), apperrs.ErrForbidden)
		})
	}
	t.Run("an editor of stacks", func(t *testing.T) {
		rig.svc.SetGate(publishGate{})
		defer rig.svc.SetGate(publishGate{publish: true})
		_, err := rig.svc.SaveStatusPage(identitytest.OwnDevice(rig.owner), "project-general", in)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	})

	bad := []struct {
		name string
		in   deploy.StatusPageInput
		want error
	}{
		{"public with nothing listed", deploy.StatusPageInput{Public: true, Title: "Acme status"}, apperrs.ErrInvalid},
		{"a stack of another project", deploy.StatusPageInput{Title: "Acme", Stacks: []deploy.StatusPageStack{{StackID: "svc-other", Name: "Other"}}}, apperrs.ErrNotFound},
		{"a display name on two lines", deploy.StatusPageInput{Title: "Acme", Stacks: []deploy.StatusPageStack{{StackID: "svc-1", Name: "Acme\nAPI"}}}, apperrs.ErrInvalid},
		{"a stack listed twice", deploy.StatusPageInput{Title: "Acme", Stacks: []deploy.StatusPageStack{{StackID: "svc-1", Name: "A"}, {StackID: "svc-1", Name: "B"}}}, apperrs.ErrInvalid},
		{"no title", deploy.StatusPageInput{Title: " ", Stacks: in.Stacks}, apperrs.ErrInvalid},
	}
	_, err := rig.db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-other', 'Other', 'OTH', 1, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, rig.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "svc-other", ProjectID: "project-other", Name: "other", Slug: "other", Machine: "m", Strategy: deploy.StrategyCompose}))
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rig.svc.SaveStatusPage(identitytest.OwnDevice(rig.owner), "project-general", tt.in)
			require.ErrorIs(t, err, tt.want)
		})
	}
	view, err := rig.svc.StatusPage(rig.owner, "project-general")
	require.NoError(t, err)
	assert.Nil(t, view.Page, "nothing refused was stored")
}

// TestStatusPage_StrangersReadOnlyWhatTheOwnerChose walks a check failing and recovering under a listed stack: the page
// shows the display name, the state and the times, never the stack's own name, its hostname, path, status code or a
// person; the recovered episode stays in its history, and an Owner's summary replaces the default at once.
func TestStatusPage_StrangersReadOnlyWhatTheOwnerChose(t *testing.T) {
	rig := newStatusRig(t)
	_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Path: ptr("/health?key=s3cret"), Enabled: on()})
	require.NoError(t, err)
	site := siteOf(rig.publish(t, true))
	for range deploy.FailuresToOpen {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckDown, Code: 503})
	}

	code, body := rig.read(t, site)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Acme API")
	assert.Contains(t, body, "Some systems down")
	assert.Contains(t, body, "Outage", "the default summary of a failed check")
	for _, private := range []string{">api<", "app.example.com", "health", "s3cret", "503", "svc-1", "u-owner"} {
		assert.NotContains(t, body, private)
	}

	for range deploy.SuccessesToClose {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUp, Code: 200})
	}
	view, err := rig.svc.StatusPage(rig.owner, "project-general")
	require.NoError(t, err)
	require.Len(t, view.Incidents, 1, "a recovered check's episode is kept")
	inc := view.Incidents[0]
	require.NotNil(t, inc.EndedAt)
	assert.Equal(t, deploy.StatusDown, inc.State)
	assert.False(t, inc.Written)

	require.ErrorIs(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(rig.owner), "project-general", "not-an-incident", "Fixed"), apperrs.ErrNotFound)
	require.ErrorIs(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(rig.owner), "project-general", inc.ID, strings.Repeat("x", deploy.MaxIncidentSummary+1)), apperrs.ErrInvalid)
	require.NoError(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(rig.owner), "project-general", inc.ID, "The API was unreachable after a certificate change."))
	_, body = rig.read(t, site)
	assert.Contains(t, body, "All systems operational")
	assert.Contains(t, body, "The API was unreachable after a certificate change.", "a summary shows on the next request, cache or not")

	require.NoError(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(rig.owner), "project-general", inc.ID, ""))
	_, body = rig.read(t, site)
	assert.Contains(t, body, "Outage", "an empty summary puts the default back")
}

// TestStatusPage_OffIsNotFoundOnTheNextRequest: switching a page off, or archiving its workspace, answers the next
// request exactly as an address that never existed, cache or not; switching it on again mints a new address.
func TestStatusPage_OffIsNotFoundOnTheNextRequest(t *testing.T) {
	rig := newStatusRig(t)
	site := siteOf(rig.publish(t, true))
	code, missing := rig.read(t, strings.Repeat("A", 22))
	require.Equal(t, http.StatusNotFound, code)
	code, _ = rig.read(t, site)
	require.Equal(t, http.StatusOK, code)

	rig.publish(t, false)
	code, body := rig.read(t, site)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, missing, body)

	again := siteOf(rig.publish(t, true))
	assert.NotEqual(t, site, again)
	code, _ = rig.read(t, site)
	assert.Equal(t, http.StatusNotFound, code, "an old address never comes back")

	_, err := rig.db.Exec(`UPDATE workspaces SET archived_at = 1 WHERE id = 'workspace-default'`)
	require.NoError(t, err)
	code, _ = rig.read(t, again)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestStatusPage_ABusyPageReadsItsStretchesOncePerWindow is the guard for the page's cache: a hundred strangers in
// thirty seconds cost one read of the stacks' stretches, the next window one more, and a change one more at once.
func TestStatusPage_ABusyPageReadsItsStretchesOncePerWindow(t *testing.T) {
	rig := newStatusRig(t)
	site := siteOf(rig.publish(t, true))
	for range 100 {
		_, err := rig.svc.PublicStatus(t.Context(), site)
		require.NoError(t, err)
	}
	assert.Equal(t, 1, rig.pages.stretchReads)

	rig.now = rig.now.Add(31 * time.Second)
	_, err := rig.svc.PublicStatus(t.Context(), site)
	require.NoError(t, err)
	assert.Equal(t, 2, rig.pages.stretchReads)

	_, err = rig.svc.SaveStatusPage(identitytest.OwnDevice(rig.owner), "project-general", deploy.StatusPageInput{
		Public: true, Title: "Acme status", Stacks: []deploy.StatusPageStack{{StackID: "svc-1", Name: "Acme public API"}},
	})
	require.NoError(t, err)
	before := rig.pages.stretchReads
	st, err := rig.svc.PublicStatus(t.Context(), site)
	require.NoError(t, err)
	assert.Equal(t, before+1, rig.pages.stretchReads)
	assert.Equal(t, "Acme public API", st.Stacks[0].Name)
}

// TestStatusPage_ThroughHTTP drives the settings routes: a body that is not JSON and a token are refused before
// anything is stored, an unknown incident is not found, and the Owner's save comes back with the page's address.
func TestStatusPage_ThroughHTTP(t *testing.T) {
	rig := newStatusRig(t)
	h := deploy.NewHandler(rig.svc).Routes()
	call := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		return rec
	}
	page := "/api/projects/project-general/status-page"
	listed := `{"public":true,"title":"Acme status","stacks":[{"stack_id":"svc-1","name":"Acme API"}]}`
	token := identity.WithActor(t.Context(), identity.Actor{ID: "u-owner"})

	assert.Equal(t, http.StatusBadRequest, call(rig.owner, http.MethodPut, page, "{").Code)
	assert.Equal(t, http.StatusForbidden, call(token, http.MethodPut, page, listed).Code)
	assert.Equal(t, http.StatusNotFound, call(rig.owner, http.MethodPut, page+"/incidents/nope", `{"summary":"Fixed"}`).Code, "no page yet")
	assert.Equal(t, http.StatusBadRequest, call(rig.owner, http.MethodPut, page+"/incidents/nope", "{").Code)

	saved := call(rig.owner, http.MethodPut, page, listed)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.Contains(t, saved.Body.String(), `"url":"https://nexul.example.com/pub/status/`)
	assert.Equal(t, http.StatusNotFound, call(rig.owner, http.MethodPut, page+"/incidents/nope", `{"summary":"Fixed"}`).Code)

	got := call(rig.owner, http.MethodGet, page, "")
	require.Equal(t, http.StatusOK, got.Code)
	assert.Contains(t, got.Body.String(), `"name":"Acme API"`)
	assert.Contains(t, got.Body.String(), `"incidents":[]`)
}

// TestStatusPage_ARemovedCheckOrStackLeavesAnHonestPage: removing a failing check keeps its incident, ended at the
// removal, with the Owner's line; removing the last listed stack drops its name on the next request, cache or not,
// and the page then claims nothing rather than "All systems operational".
func TestStatusPage_ARemovedCheckOrStackLeavesAnHonestPage(t *testing.T) {
	rig := newStatusRig(t)
	saved, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Enabled: on()})
	require.NoError(t, err)
	site := siteOf(rig.publish(t, true))
	for range deploy.FailuresToOpen {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckDown, Code: 503})
	}
	view, err := rig.svc.StatusPage(rig.owner, "project-general")
	require.NoError(t, err)
	require.Len(t, view.Incidents, 1)
	require.NoError(t, rig.svc.SaveIncidentSummary(identitytest.OwnDevice(rig.owner), "project-general", view.Incidents[0].ID, "The API is unreachable."))

	rig.now = rig.now.Add(10 * time.Minute)
	require.NoError(t, rig.svc.DeleteCheck(t.Context(), "svc-1", saved.ID))
	view, err = rig.svc.StatusPage(rig.owner, "project-general")
	require.NoError(t, err)
	require.Len(t, view.Incidents, 1, "the incident outlives its check")
	require.NotNil(t, view.Incidents[0].EndedAt)
	assert.Equal(t, rig.now, *view.Incidents[0].EndedAt, "it ends when the check was removed")
	assert.True(t, view.Incidents[0].Written)
	_, body := rig.read(t, site)
	assert.Contains(t, body, "The API is unreachable.")
	assert.Contains(t, body, "All systems operational")

	require.NoError(t, rig.store.Stacks.Delete(t.Context(), "svc-1"))
	_, body = rig.read(t, site)
	assert.NotContains(t, body, "Acme API", "a deleted stack's name leaves at once")
	assert.NotContains(t, body, "All systems operational")
	assert.Contains(t, body, "No services are listed on this page yet")
}
