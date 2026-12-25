package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// scopesBeforeFile is the one scope that opened each route until ADR 0599.
const scopesBeforeFile = "testdata/scopes_before_0599.txt"

// unprovenRoutesFile lists the routes TestRoutePermissions_AreWhatEachUseCaseAsks cannot bring to their check, with why.
const unprovenRoutesFile = "testdata/route_permissions_unproven.txt"

// tabbed is a testdata file's lines, comments left out, by their first column.
func tabbed(t *testing.T, file string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	out := map[string]string{}
	for line := range strings.Lines(string(raw)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && !strings.HasPrefix(line, "#") {
			out[key] = value
		}
	}
	return out
}

// TestScopes_ATokenMadeBeforeOpensExactlyWhatItOpenedThen walks every route over every scope: with the mark migration
// 0601 leaves on it, a token opens a route by the scope that opened it before and by no other.
func TestScopes_ATokenMadeBeforeOpensExactlyWhatItOpenedThen(t *testing.T) {
	t.Parallel()
	before := tabbed(t, scopesBeforeFile)
	require.Greater(t, len(before), 800, "the file holds every route there was")
	for route, opened := range before {
		method, path, _ := strings.Cut(route, " ")
		path = strings.ReplaceAll(pathParam.ReplaceAllString(path, "zzz"), "/zzz/envelope/zzz", "/1/envelope")
		for _, scope := range permissions.AllActions() {
			got := integrations.RequireScope(method, path, []string{string(scope), identity.ScopesAsBefore}) == nil
			assert.Equal(t, string(scope) == opened, got, "%s with %s, opened by %s before", route, scope, opened)
		}
	}
}

// walkBody fills what most writes ask of a body before they ask who sent it.
func (v plantedView) walkBody() string {
	return strings.NewReplacer("$ticket", v.f.ticket.ID, "$project", pGeneral, "$workspace", wsDefault, "$other", wsOther, "$doc", v.f.doc, "$stack", v.f.stack, "$play", v.play).Replace(`{
"workspace_id":"$workspace","target_workspace_id":"$other","project_id":"$project","target_project_id":"$project","destination_project_id":"$project",
"stack_id":"$stack","ticket_id":"$ticket","doc_id":"$doc","message_id":"m","play_id":"$play","target_type":"ticket","target_id":"$ticket",
"name":"x","title":"x","label":"x","body":"x","message":"x","text":"x","command":"true","reason":"because","owner":"acme","repo":"app","branch":"x","login":"alice",
"role_id":"role-plain","role_ids":["role-plain"],"type_id":"t","blocker_id":"x","parent_id":"x","into_id":"x","origin_id":"x","actual":"x","head_sha":"abcdef1234567",
"classification":"flaky","count":2,"number":7,"template":"acme/app","option":"x","edits":[{"find":"a","replace":"b"}],"expected_version":1,"enabled":true,
"kind":"ticket_body","key":"task","color":"#336699","config_values":{},"path":"/","paths":["/"],"question":"x","cycle_days":7}`)
}

// TestRoutePermissions_AreWhatEachUseCaseAsks sends each route that names a permission as a member who holds every
// permission but those it names: the refusal names one of them, so the scope that opens the route to a token is one its
// use-case asks (ADR 0599). A route the walk cannot bring to its check is listed with why, so a new route proves its row
// here or says why it can't.
func TestRoutePermissions_AreWhatEachUseCaseAsks(t *testing.T) {
	t.Parallel()
	v := newPlantedView(t)
	v.seedForWalk(t)
	role, err := v.f.store.Roles.Get(t.Context(), "role-reader")
	require.NoError(t, err)
	hold := func(all permissions.Set) {
		role.Permissions = all
		require.NoError(t, v.f.store.Roles.Update(t.Context(), role))
	}
	every := permissions.AllActions()
	unproven, asked, body := tabbed(t, unprovenRoutesFile), 0, v.walkBody()
	require.True(t, json.Valid([]byte(body)))
	for _, route := range allRoutes(t, v.h) {
		named := slices.DeleteFunc(slices.Concat(permissions.Routes[route], permissions.ReadRoutes[route]), func(p string) bool { return p == "none" })
		method, path, _ := strings.Cut(route, " ")
		if _, outside := asksOutside[path]; len(named) == 0 || outside || strings.HasPrefix(path, "/api/auth/") {
			continue
		}
		asked++
		path = v.walkPath(t, path)
		hold(permissions.SetOf(slices.DeleteFunc(slices.Clone(every), func(a permissions.Action) bool { return slices.Contains(named, string(a)) })...))
		rec, proven := v.do(t, uReader, method, path, body), false
		for _, answer := range []*httptest.ResponseRecorder{v.do(t, uReader, method, path, `{}`), rec} {
			proven = proven || answer.Code == http.StatusForbidden && slices.ContainsFunc(named, func(p string) bool { return strings.Contains(answer.Body.String(), p) })
		}
		// A read that hides what it refuses is found only with the permission.
		if method == http.MethodGet && !proven && rec.Code >= http.StatusBadRequest {
			hold(permissions.SetOf(every...))
			proven = v.do(t, uReader, method, path, "").Code == http.StatusOK
		}
		_, listed := unproven[route]
		assert.NotEqual(t, proven, listed, "%s names %v, and answered %d %.200s: fix its row until its use-case refuses that, or keep %s true (listed: %t)",
			route, named, rec.Code, rec.Body.String(), unprovenRoutesFile, listed)
		delete(unproven, route)
	}
	assert.Greater(t, asked, 400, "the walk no longer reaches the routes")
	assert.Empty(t, unproven, "listed in %s, but gone or no longer asked", unprovenRoutesFile)
}

// TestReadRoutes_NameOnlyRealRoutesAndCatalogActions: a row for a read that moved would leave the read to its path's scope.
func TestReadRoutes_NameOnlyRealRoutesAndCatalogActions(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	routes := allRoutes(t, h)
	for route, named := range permissions.ReadRoutes {
		assert.Contains(t, routes, route)
		for _, name := range named {
			_, known := permissions.ParseAction(name)
			assert.True(t, known || name == "none", "%s names %q, which is not a catalog action", route, name)
		}
	}
}

// openedSince is every route a token could not open before ADR 0599 and now can, with why that is safe: each is one
// thing its permission names, and none holds a credential, sends data out or takes an instance's setting away.
var openedSince = map[string]string{
	"GET /api/releases":                         "a project's release list, as tickets are read",
	"GET /api/releases/{id}":                    "a release, as its tickets are read",
	"GET /api/releases/{id}/tickets":            "a release's tickets",
	"POST /api/releases":                        "names a release, as a ticket is written",
	"PATCH /api/releases/{id}":                  "changes one",
	"DELETE /api/releases/{id}":                 "deletes one, its tickets kept, for tickets:delete",
	"POST /api/releases/{id}/notes":             "writes the notes, and the doc for docs:write",
	"GET /api/ticket-fields":                    "the fields a project's tickets have",
	"POST /api/ticket-fields":                   "adds one, as the board's other settings",
	"PATCH /api/ticket-fields/{id}":             "changes one",
	"GET /api/ticket-views":                     "the views shared in a project, never a person's own",
	"GET /api/visual/pages":                     "the pages a project compares pictures of",
	"PUT /api/visual/pages":                     "sets them, as the project's other settings",
	"GET /api/visual/pictures/{id}":             "a picture on a ticket",
	"PATCH /api/error-groups/{id}":              "resolves or archives an error of a stack, as its other states",
	"GET /api/machines/deployable":              "the machines Deploy to is held on, which GET /api/machines lists",
	"GET /api/machines/{id}/metrics":            "the load of one of them",
	"PATCH /api/meetings/{id}":                  "changes a meeting of its person's, or for calendar:delete anyone's",
	"POST /api/invitations":                     "invites to roles holding no more than the token does",
	"POST /api/invitations/{invitationID}/send": "mails the link of one, which the sender holds",
	"DELETE /api/invitations/{invitationID}":    "ends an invitation",
	"DELETE /api/templates/{kind}":              "what POST /api/templates/delete did for the same permission",
}

// TestScopes_WhatWasClosedToEveryTokenStaysClosedUnlessNamed compares what every token was refused with what one is now.
func TestScopes_WhatWasClosedToEveryTokenStaysClosedUnlessNamed(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	before, named := tabbed(t, scopesBeforeFile), maps.Clone(openedSince)
	var every []string
	for _, a := range permissions.AllActions() {
		every = append(every, string(a))
	}
	for _, route := range allRoutes(t, h) {
		if scope, there := before[route]; !there || scope != "-" {
			continue
		}
		method, path, _ := strings.Cut(route, " ")
		_, listed := named[route]
		opens := integrations.RequireScope(method, pathParam.ReplaceAllString(path, "zzz"), every) == nil
		assert.Equal(t, listed, opens, "%s was closed to every token: close it in integrations/gateway.go, or say in openedSince and ADR 0599 why it is safe", route)
		delete(named, route)
	}
	assert.Empty(t, named, "named as opened, but no such route was closed")
}

// TestScopeCatalog_OffersWhatATokenCanUse: a permission is offered for a token when it opens a route a token may finish or
// an event takes it, so no box in the picker means nothing.
func TestScopeCatalog_OffersWhatATokenCanUse(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	uses := map[string]bool{}
	for _, action := range eventcatalog.Permissions() {
		uses[string(action)] = true
	}
	// Refused to a token but for what it leaves behind: a proposal to delete it, which a person accepts (ADR 0265).
	const proposes = "DELETE /api/memories/{id}"
	for _, route := range allRoutes(t, h) {
		method, path, _ := strings.Cut(route, " ")
		for _, a := range permissions.AllActions() {
			if !uses[string(a)] && (route == proposes || !slices.Contains(consentRoutes, route)) && integrations.RequireScope(method, pathParam.ReplaceAllString(path, "zzz"), []string{string(a)}) == nil {
				uses[string(a)] = true
			}
		}
	}
	offered := map[string]bool{}
	for _, info := range integrations.Catalog() {
		offered[string(info.Value)] = true
	}
	for _, a := range permissions.AllActions() {
		// A domain's read is always offered, since the picker opens the domain's other permissions with it.
		if strings.HasSuffix(string(a), ":read") {
			assert.True(t, offered[string(a)], a)
			continue
		}
		assert.Equal(t, uses[string(a)], offered[string(a)], "%s: list it in integrations' opensNothing exactly while it opens nothing", a)
	}
}
