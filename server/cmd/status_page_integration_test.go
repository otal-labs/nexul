package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// statusStacks seeds two stacks of project-general, the second with an outage still open.
func statusStacks(t *testing.T, store *storage.Store) {
	t.Helper()
	now := time.Now().UTC()
	for _, id := range []string{"stack-site", "stack-billing"} {
		require.NoError(t, store.Stacks.Create(t.Context(), &deploy.Stack{ID: id, ProjectID: "project-general", Name: id, Slug: id, Machine: "m1", Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now}))
	}
	require.NoError(t, store.Outages.Open(t.Context(), &deploy.Outage{ID: "outage-billing", StackID: "stack-billing", Service: "worker", Container: "c-1", StartedAt: now.Add(-time.Hour)}))
}

// onDevice is a person signed in to the web app, as the session middleware attaches them.
func onDevice(userID string) context.Context {
	return withTestMemo(identity.WithActor(context.Background(), identity.Actor{ID: userID, Session: true}))
}

// TestStatusPage_ARuleOnAStackDenyingPublishKeepsItOffThePage: bob's role holds stacks:publish, and a rule on the
// billing stack denies it to that role. He may list the site stack, but neither list the billing stack nor write the
// line strangers read for its incident; once the Owner lists it, his save that keeps it is refused too.
func TestStatusPage_ARuleOnAStackDenyingPublishKeepsItOffThePage(t *testing.T) {
	t.Parallel()
	_, store, svc := newRouter(t)
	owner, _ := signedInOwner(t, store, svc)
	statusStacks(t, store)
	ctx := t.Context()
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-bob", Provider: auth.ProviderGitHub, ProviderUserID: "bob", Login: "bob"})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, store.Roles.Create(ctx, &roles.Role{ID: "role-publisher", WorkspaceID: "workspace-default", Name: "Publisher", Permissions: permissions.SetOf(permissions.StacksRead, permissions.StacksPublish), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-bob", WorkspaceID: "workspace-default", RoleID: "role-publisher", CreatedAt: now}))
	require.NoError(t, store.Access.SetRole(ctx, "project", "project-general", "role-publisher", permissions.SetOf(permissions.ProjectsOpen), nil))
	require.NoError(t, svc.accessSvc.SetRules(as(owner), owner, "stack", []string{"stack-billing"}, access.Targets{RoleIDs: []string{"role-publisher"}}, []permissions.Action{permissions.StacksPublish}, access.StateDeny))

	site := deploy.StatusPageInput{Public: true, Title: "Acme", Stacks: []deploy.StatusPageStack{{StackID: "stack-site", Name: "Website"}}}
	both := deploy.StatusPageInput{Public: true, Title: "Acme", Stacks: append(site.Stacks, deploy.StatusPageStack{StackID: "stack-billing", Name: "Billing"})}
	_, err = svc.deploySvc.SaveStatusPage(identitytest.OwnDevice(onDevice("u-bob")), "project-general", site)
	require.NoError(t, err, "a stack no rule holds back")
	_, err = svc.deploySvc.SaveStatusPage(identitytest.OwnDevice(onDevice("u-bob")), "project-general", both)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	_, err = svc.deploySvc.SaveStatusPage(identitytest.OwnDevice(onDevice(owner)), "project-general", both)
	require.NoError(t, err)
	require.ErrorIs(t, svc.deploySvc.SaveIncidentSummary(identitytest.OwnDevice(onDevice("u-bob")), "project-general", "outage-billing", "Invoices are late."), apperrs.ErrForbidden)
	_, err = svc.deploySvc.SaveStatusPage(identitytest.OwnDevice(onDevice("u-bob")), "project-general", deploy.StatusPageInput{Title: "Acme", Stacks: both.Stacks})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "switching off a page that lists it is publishing it too")
	require.NoError(t, svc.deploySvc.SaveIncidentSummary(identitytest.OwnDevice(onDevice(owner)), "project-general", "outage-billing", "Invoices are late."))
}

// TestStatusPage_SharesTheDocSitesBudget goes through the real router: a reader who spent their budget on doc sites is
// refused the status page too, so one gate serves every public route and no route doubles a stranger's budget.
func TestStatusPage_SharesTheDocSitesBudget(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	owner, _ := signedInOwner(t, store, svc)
	statusStacks(t, store)
	session, err := svc.authSvc.CreateSession(t.Context(), owner)
	require.NoError(t, err)
	rec := callAPI(t, h, http.MethodPut, "/api/projects/project-general/status-page", session, `{"public":true,"title":"Acme","stacks":[{"stack_id":"stack-site","name":"Website"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	page := mustJSON[deploy.StatusPage](t, rec)
	path := page.URL[strings.Index(page.URL, deploy.StatusPath):]

	require.Equal(t, http.StatusOK, visit(h, http.MethodGet, path, "").Code)
	spent := false
	for range 10 * publicweb.Burst {
		if visit(h, http.MethodGet, "/pub/"+strings.Repeat("A", 22)+"/llms.txt", "").Code == http.StatusTooManyRequests {
			spent = true
			break
		}
	}
	require.True(t, spent, "doc-site reads spend the budget")
	// The budget refills 5 a second however slow the run, so count: a status page with a budget of its own would answer
	// all ten, a shared one at most the few a refill allows.
	answered := 0
	for range 10 {
		if visit(h, http.MethodGet, path, "").Code == http.StatusOK {
			answered++
		}
	}
	assert.Less(t, answered, 5, "the status page spends the budget the doc sites spent")
}

// TestMCP_ASessionsBearerIsAnAgentsCall goes through the real router: /mcp serves a browser session's bearer like any
// token, and a call there is still an agent's, so it is refused the heartbeat ping URL only a person in the web app is
// handed, while the same session gets it over the API.
func TestMCP_ASessionsBearerIsAnAgentsCall(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	owner, _ := signedInOwner(t, store, svc)
	statusStacks(t, store)
	session, err := svc.authSvc.CreateSession(t.Context(), owner)
	require.NoError(t, err)

	text, failed := toolText(t, h, session, "stack_update", `{"id":"stack-site","add_check":{"kind":"heartbeat"}}`)
	assert.True(t, failed, text)
	assert.Contains(t, text, "handed only to a person signed in to the web app")

	rec := callAPI(t, h, http.MethodPost, "/api/stacks/stack-site/checks", session, `{"kind":"heartbeat"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.NotEmpty(t, mustJSON[deploy.CheckSaved](t, rec).PingURL)
}
