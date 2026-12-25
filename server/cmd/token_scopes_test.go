package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestScopedTokens_MintNothingWiderThanThemselves: an automation or integration token that may create automations or
// integrations hands out none holding a scope it lacks, nor a fresh token for a sibling that holds one; within its
// own scopes it still may.
func TestScopedTokens_MintNothingWiderThanThemselves(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	parent, automation, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "parent", []string{"automations:write", "integrations:write", "tickets:read"})
	require.NoError(t, err)
	_, err = c.f.svc.automationsSvc.SetEnabled(ctx, uOwner, parent.ID, true)
	require.NoError(t, err)
	sibling, _, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "sibling", []string{"accounts:write"})
	require.NoError(t, err)
	integration, _, _, err := c.f.svc.integrationsSvc.Install(identitytest.OwnDevice(ctx), uOwner, "parent", integrations.TrustVerified, "",
		[]integrations.Scope{"automations:write", "integrations:write", "tickets:read"})
	require.NoError(t, err)

	for name, token := range map[string]string{"automation": automation, "integration": integration} {
		wider := c.doWith(t, token, http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"child","scopes":["accounts:write"]}`)
		assert.Equal(t, http.StatusForbidden, wider.Code, "%s token created an automation wider than itself: %s", name, wider.Body.String())
		rotated := c.doWith(t, token, http.MethodPost, "/api/automations/"+sibling.ID+"/token", "")
		assert.Equal(t, http.StatusForbidden, rotated.Code, "%s token minted a token for an automation wider than itself: %s", name, rotated.Body.String())
		install := c.doWith(t, token, http.MethodPost, "/api/integrations", `{"name":"child","trust_tier":"verified","scopes":["accounts:write"]}`)
		assert.Equal(t, http.StatusForbidden, install.Code, "%s token installed an integration wider than itself: %s", name, install.Body.String())
		within := c.doWith(t, token, http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"child `+name+`","scopes":["tickets:read"]}`)
		assert.Equal(t, http.StatusCreated, within.Code, "%s token: %s", name, within.Body.String())
	}
	session := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"owner's","scopes":["accounts:write","automations:write"]}`)
	assert.Equal(t, http.StatusCreated, session.Code, "the Owner's own session creates any scope: %s", session.Body.String())
	install := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/integrations", `{"name":"owner's","trust_tier":"verified","scopes":["accounts:write"]}`)
	assert.Equal(t, http.StatusCreated, install.Code, "the Owner's own session installs any scope: %s", install.Body.String())
	rotated := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/automations/"+sibling.ID+"/token", "")
	assert.Equal(t, http.StatusCreated, rotated.Code, "the Owner's own session re-mints any token: %s", rotated.Body.String())
}

// scopedTokens is an integration and an automation of the Owner's holding exactly scopes, a write's read not added.
func scopedTokens(t *testing.T, c consentCast, scopes ...string) map[string]string {
	t.Helper()
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	name := ids.New()
	auto, automation, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, name, []string{"events:read"})
	require.NoError(t, err)
	_, err = c.f.svc.automationsSvc.SetEnabled(ctx, uOwner, auto.ID, true)
	require.NoError(t, err)
	integration, _, install, err := c.f.svc.integrationsSvc.Install(identitytest.OwnDevice(ctx), uOwner, name, integrations.TrustVerified, "", []integrations.Scope{"events:read"})
	require.NoError(t, err)
	held, err := json.Marshal(scopes)
	require.NoError(t, err)
	_, err = c.f.db.ExecContext(t.Context(), `UPDATE automations SET scopes = CAST(?1 AS BLOB) WHERE id = ?2`, string(held), auto.ID)
	require.NoError(t, err)
	_, err = c.f.db.ExecContext(t.Context(), `UPDATE integration_installs SET scopes = ?1 WHERE id = ?2`, string(held), install.ID)
	require.NoError(t, err)
	return map[string]string{"automation": automation, "integration": integration}
}

// TestScopedTokens_DoWhatTheirScopesNameAndNothingElse sends each request as the Owner's integration and automation, whose
// person may do all of it: what is served is what the scopes name, and a token made before ADR 0599 is served what it was.
func TestScopedTokens_DoWhatTheirScopesNameAndNothingElse(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	ctx := t.Context()
	private := c.f.dm.ID
	role := "/api/workspaces/" + wsDefault + "/roles"
	named := func(permissions string) func() string {
		return func() string { return `{"name":"` + ids.New() + `","actions":[` + permissions + `]}` }
	}
	text := func(body string) func() string { return func() string { return body } }
	for _, tc := range []struct {
		name         string
		scopes       []string
		method, path string
		body         func() string
		want         int
	}{
		{"a role is made by roles:write", []string{"roles:write", "tickets:read"}, "POST", role, named(`"tickets:read"`), http.StatusCreated},
		{"but holds nothing the token lacks", []string{"roles:write", "tickets:read"}, "POST", role, named(`"tickets:write"`), http.StatusForbidden},
		{"and not by workspaces:write", []string{"workspaces:write"}, "POST", role, named(``), http.StatusForbidden},
		{"before, workspaces:write made it", []string{"workspaces:write", identity.ScopesAsBefore}, "POST", role, named(`"tickets:write"`), http.StatusCreated},
		{"before, roles:write did not", []string{"roles:write", identity.ScopesAsBefore}, "POST", role, named(``), http.StatusForbidden},
		{"deleting a role takes both its permissions", []string{"roles:delete"}, "DELETE", role + "/role-lite", text(``), http.StatusForbidden},
		{"a ticket is filed by tickets:write", []string{"tickets:write"}, "POST", "/api/tickets", text(`{"project_id":"` + pGeneral + `","title":"Login is slow"}`), http.StatusCreated},
		{"and labelled by it", []string{"tickets:write"}, "POST", "/api/tickets/" + c.f.ticket.ID + "/labels", text(`{"label":"ios/16"}`), http.StatusOK},
		{"and unlabelled, a slash in the label", []string{"tickets:write"}, "DELETE", "/api/tickets/" + c.f.ticket.ID + "/labels/ios%2F16", text(``), http.StatusOK},
		{"before, that took tickets:delete", []string{"tickets:write", identity.ScopesAsBefore}, "DELETE", "/api/tickets/" + c.f.ticket.ID + "/labels/x", text(``), http.StatusForbidden},
		{"a channel is posted in by channels:post", []string{"channels:post"}, "POST", "/api/chat/conversations/" + c.f.channel.ID + "/messages", text(`{"body":"hi"}`), http.StatusCreated},
		{"not by chat:write", []string{"chat:write"}, "POST", "/api/chat/conversations/" + c.f.channel.ID + "/messages", text(`{"body":"hi"}`), http.StatusForbidden},
		{"which posts in a direct message", []string{"chat:write", "chat:read"}, "POST", "/api/chat/conversations/" + private + "/messages", text(`{"body":"hi"}`), http.StatusCreated},
		{"a ticket's file is read by tickets:read", []string{"tickets:read"}, "GET", "/api/attachments?ticket_id=" + c.f.ticket.ID, text(``), http.StatusOK},
		{"not by attachments:read alone", []string{"attachments:read"}, "GET", "/api/attachments?ticket_id=" + c.f.ticket.ID, text(``), http.StatusForbidden},
		{"nor by docs:read", []string{"docs:read"}, "GET", "/api/attachments?ticket_id=" + c.f.ticket.ID, text(``), http.StatusForbidden},
		{"before, by attachments:read", []string{"attachments:read", identity.ScopesAsBefore}, "GET", "/api/attachments?ticket_id=" + c.f.ticket.ID, text(``), http.StatusOK},
		{"a play is read by plays:read", []string{"plays:read"}, "GET", "/api/workspaces/" + wsDefault + "/plays", text(``), http.StatusOK},
		{"accounts stay closed", []string{"accounts:write"}, "POST", "/api/auth/accounts/" + uPlain + "/disable", text(``), http.StatusForbidden},
	} {
		for kind, token := range scopedTokens(t, c, tc.scopes...) {
			rec := c.doWith(t, token, tc.method, tc.path, tc.body())
			assert.Equal(t, tc.want, rec.Code, "%s (%s): %s", tc.name, kind, rec.Body.String())
			mcp := c.doWith(t, token, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
			assert.Equal(t, http.StatusUnauthorized, mcp.Code, "no scoped token reaches a tool")
		}
	}

	owner := identity.WithActor(ctx, identity.Actor{ID: uOwner, Session: true})
	newer, _, err := c.f.svc.automationsSvc.Create(owner, uOwner, wsDefault, "newer", []string{"roles:write"})
	require.NoError(t, err)
	for kind, token := range scopedTokens(t, c, "automations:write", "roles:write", "roles:read", identity.ScopesAsBefore) {
		child := c.doWith(t, token, http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"child of `+kind+`","scopes":["roles:write"]}`)
		require.Equal(t, http.StatusCreated, child.Code, child.Body.String())
		assert.Contains(t, child.Body.String(), identity.ScopesAsBefore, "what an older %s mints opens no more than it does", kind)
		rotated := c.doWith(t, token, http.MethodPost, "/api/automations/"+newer.ID+"/token", "")
		assert.Equal(t, http.StatusForbidden, rotated.Code, "an older %s took a newer one's token, which opens more: %s", kind, rotated.Body.String())
	}
}

// ownThings are what is the Owner's alone: a file and a message to come in a direct message, and a computer.
type ownThings struct{ dm, file, later, computer string }

func plantOwnThings(t *testing.T, c consentCast) ownThings {
	t.Helper()
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	file, err := c.f.svc.attachmentsSvc.Upload(ctx, attachments.Owner{ConversationID: c.f.dm.ID}, "private.txt", []byte("PRIVATE"))
	require.NoError(t, err)
	later, err := c.f.svc.chatSvc.ScheduleMessage(ctx, c.f.dm.ID, uOwner, chat.ScheduleInput{Body: "later", SendAt: time.Now().Add(time.Hour), Timezone: "UTC"})
	require.NoError(t, err)
	seedRow(t, c.f.db, "pairing_computers", map[string]any{"id": "c-own", "user_id": uOwner, "name": "Laptop", "server_url": "http://127.0.0.1:1"})
	return ownThings{dm: c.f.dm.ID, file: file.ID, later: later.ID, computer: "c-own"}
}

func shareComputer(id string) string {
	return `{"resource_type":"computer","resource_ids":["` + id + `"],"user_ids":["` + uWriter + `"],"actions":["computers:run_commands"],"state":"allow"}`
}

// TestRoutePermissions_NoneIsItsPersonsAlone: a row that names permissions beside none covers a thing that is a person's own,
// for which the use-case asks them nothing. No permission the row names stands for that: each is tried there, as the Owner,
// whose own session is served. A new such row says here what its own thing is.
func TestRoutePermissions_NoneIsItsPersonsAlone(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	own := plantOwnThings(t, c)
	message := "/api/chat/conversations/" + own.dm
	cases := map[string]struct{ path, body string }{
		"POST /api/chat/conversations/{id}/messages":           {message + "/messages", `{"body":"hi"}`},
		"POST /api/chat/conversations/{id}/scheduled-messages": {message + "/scheduled-messages", `{"body":"hi","send_at":"2099-01-01T09:00:00Z","timezone":"UTC"}`},
		"POST /api/chat/scheduled-messages/{id}/send":          {"/api/chat/scheduled-messages/" + own.later + "/send", `{}`},
		"GET /api/attachments":                                 {"/api/attachments?conversation_id=" + own.dm, ""},
		"GET /api/attachments/{id}":                            {"/api/attachments/" + own.file, ""},
		"GET /api/attachments/{id}/trace":                      {"/api/attachments/" + own.file + "/trace", ""},
		"POST /api/attachments":                                {"/api/attachments", ""},
		"DELETE /api/attachments/{id}":                         {"/api/attachments/" + own.file, ""},
		"PUT /api/permissions":                                 {"/api/permissions", shareComputer(own.computer)},
		"GET /api/permissions":                                 {"/api/permissions?resource_type=computer&resource_id=" + own.computer, ""},
	}
	// Whoever holds the permission the row names may do the same to everybody's, so the person's own is no more.
	sameEitherWay := []string{"POST /api/chat/dms", "PATCH /api/plays/runs/{trailID}", "POST /api/plays/case-runs/{runID}/stop"}
	// A trace is a Playwright zip, which a text file is not, so its owner is told that.
	notATrace := "GET /api/attachments/{id}/trace"
	send := func(token, route string) *httptest.ResponseRecorder {
		method, _, _ := strings.Cut(route, " ")
		if route != "POST /api/attachments" {
			return c.doWith(t, token, method, cases[route].path, cases[route].body)
		}
		var form bytes.Buffer
		w := multipart.NewWriter(&form)
		require.NoError(t, w.WriteField("conversation_id", own.dm))
		part, err := w.CreateFormFile("file", "a.txt")
		require.NoError(t, err)
		_, err = part.Write([]byte("hi"))
		require.NoError(t, err)
		require.NoError(t, w.Close())
		return c.doWith(t, token, method, "/api/attachments", form.String(), "Content-Type", w.FormDataContentType())
	}
	for _, table := range []map[string][]string{permissions.Routes, permissions.ReadRoutes} {
		for route, row := range table {
			named := slices.DeleteFunc(slices.Clone(row), func(p string) bool { return p == "none" })
			method, path, _ := strings.Cut(route, " ")
			closed := integrations.RequireScope(method, pathParam.ReplaceAllString(path, "zzz"), named) != nil
			if len(named) == len(row) || len(named) == 0 || closed || slices.Contains(sameEitherWay, route) {
				continue
			}
			if _, given := cases[route]; !assert.True(t, given, "%s covers something of a person's own beside %v: say here what, and refuse a token it", route, named) {
				continue
			}
			for kind, token := range scopedTokens(t, c, append(named, "chat:read")...) {
				rec := send(token, route)
				assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code, "%s, %s holding %v: %s", route, kind, named, rec.Body.String())
			}
		}
	}
	for _, route := range slices.Sorted(maps.Keys(cases)) {
		if route == "DELETE /api/attachments/{id}" || route == notATrace {
			continue
		}
		rec := send(c.sessions[uOwner], route)
		assert.Less(t, rec.Code, http.StatusMultipleChoices, "the Owner's own %s: %s", route, rec.Body.String())
	}
	assert.Less(t, send(c.sessions[uOwner], "DELETE /api/attachments/{id}").Code, http.StatusMultipleChoices)
}

// TestScopedTokens_HandOutNothingTheyLack: what a token could give someone, or have run, that holds more than it does.
func TestScopedTokens_HandOutNothingTheyLack(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	withMachineM1(t, c.f)
	own := plantOwnThings(t, c)
	_, err := c.f.db.ExecContext(t.Context(), `UPDATE instance_settings SET instance_url = 'https://nexul.example.com'`)
	require.NoError(t, err)
	require.NoError(t, c.f.store.Access.SetRole(t.Context(), "machine", machineM1, "role-plain", permissions.SetOf(permissions.MachinesSee, permissions.MachinesShell), permissions.Set{}))
	require.NoError(t, c.f.store.Access.SetRole(t.Context(), "project", pGeneral, "role-lite", permissions.SetOf(permissions.ProjectsOpen), permissions.Set{}))
	sibling, _, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "sibling", []string{"roles:write"})
	require.NoError(t, err)
	peer, _, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "peer", []string{"tickets:read"})
	require.NoError(t, err)
	pushed, err := c.f.svc.automationVersionsSvc.Push(ctx, uOwner, sibling.ID, "export {}", "", "")
	require.NoError(t, err)
	secret, err := c.f.svc.chatSvc.CreatePrivateChannel(t.Context(), wsDefault, uReader, "layoffs", chat.KindChannel, []string{uReader})
	require.NoError(t, err)
	now := time.Now().Unix()
	seedRow(t, c.f.db, "automation_hosts", map[string]any{"id": "host-1", "name": "jobs", "machine": "m1", "last_seen": now})
	seedRow(t, c.f.db, "automations", map[string]any{"id": "shipped-1", "workspace_id": wsDefault, "name": "Shipped", "kind": "default", "token_hash": "h-shipped", "scopes": `["tickets:read","tickets:write"]`})
	invite := func(role string) string {
		return `{"grants":[{"workspace_id":"` + wsDefault + `","role_ids":["` + role + `"]}],"expires_in_days":1}`
	}
	member := "/api/workspaces/" + wsDefault + "/members/" + uLite
	area := `{"resource_type":"instance_area","resource_ids":["instance"],"user_ids":["` + uReader + `"],"actions":["instance:read"],"state":"deny"}`
	version, host, settings := `{"code":"export {}"}`, `{"host_id":"host-1"}`, `{"config_values":{"channel":"ops"}}`
	page, hide := "/api/workspaces/"+wsDefault+"/access", `{"channels":[{"channel_id":"`+c.f.channel.ID+`","hidden_role_ids":["role-reader"]}]}`
	rules := "/api/permissions?resource_type=channel&resource_id=" + secret.ID
	deny := `{"resource_type":"channel","resource_ids":["` + secret.ID + `"],"user_ids":["` + uReader + `"],"actions":["channels:read"],"state":"deny"}`
	for _, tc := range []struct {
		name               string
		scopes             []string
		method, path, body string
		want               int
	}{
		{"an invitation to a role holding more", []string{"members:write"}, "POST", "/api/invitations", invite("role-lite"), http.StatusForbidden},
		{"one to a role holding as much", []string{"members:write", "tickets:read", "channels:post"}, "POST", "/api/invitations", invite("role-lite"), http.StatusCreated},
		{"a role whose rule opens a machine", []string{"members:write", "channels:post"}, "PATCH", member, `{"role_ids":["role-lite","role-plain"]}`, http.StatusForbidden},
		{"the same with the machine's permission", []string{"members:write", "channels:post", "machines:shell", "tickets:read"}, "PATCH", member, `{"role_ids":["role-lite","role-plain"]}`, http.StatusNoContent},
		{"a deny on an instance area", []string{"machines:write", "projects:access"}, "PUT", "/api/permissions", area, http.StatusForbidden},
		{"the rules of one", []string{"permissions:write", "permissions:read"}, "GET", "/api/permissions?resource_type=instance_area&resource_id=instance", "", http.StatusForbidden},
		{"code for an automation holding more", []string{"automations:write"}, "POST", "/api/automations/" + sibling.ID + "/versions", version, http.StatusForbidden},
		{"merging it", []string{"automations:write"}, "POST", "/api/automations/" + sibling.ID + "/versions/" + pushed.ID + "/merge", "", http.StatusForbidden},
		{"code for one holding no more", []string{"automations:write", "tickets:read"}, "POST", "/api/automations/" + peer.ID + "/versions", version, http.StatusCreated},
		{"an older token, code for one made since", []string{"automations:write", "roles:write", identity.ScopesAsBefore}, "POST", "/api/automations/" + sibling.ID + "/versions", version, http.StatusForbidden},
		{"moving it to another host", []string{"automations:write", "machines:deploy"}, "PATCH", "/api/automations/" + sibling.ID + "/host", host, http.StatusForbidden},
		{"moving one holding no more", []string{"automations:write", "machines:deploy", "tickets:read"}, "PATCH", "/api/automations/" + peer.ID + "/host", host, http.StatusOK},
		{"code for a shipped default holding more", []string{"automations:write"}, "POST", "/api/automations/shipped-1/versions", version, http.StatusForbidden},
		{"an older token, code for a shipped default", []string{"automations:write", identity.ScopesAsBefore}, "POST", "/api/automations/shipped-1/versions", version, http.StatusCreated},
		{"an older token, a shipped default's token", []string{"automations:write", "tickets:read", "tickets:write", identity.ScopesAsBefore}, "POST", "/api/automations/shipped-1/token", "", http.StatusCreated},
		{"an older token, the token of one holding more", []string{"automations:write", identity.ScopesAsBefore}, "POST", "/api/automations/shipped-1/token", "", http.StatusForbidden},
		{"the settings of an automation holding more", []string{"automations:write"}, "PATCH", "/api/automations/" + sibling.ID + "/config", settings, http.StatusForbidden},
		{"of one holding no more", []string{"automations:write", "tickets:read"}, "PATCH", "/api/automations/" + peer.ID + "/config", settings, http.StatusOK},
		{"an older token, of one made since", []string{"automations:write", identity.ScopesAsBefore}, "PATCH", "/api/automations/" + sibling.ID + "/config", settings, http.StatusForbidden},
		{"an older token, of a shipped default holding more", []string{"automations:write", identity.ScopesAsBefore}, "PATCH", "/api/automations/shipped-1/config", settings, http.StatusOK},
		{"hiding a channel on the access page", []string{"projects:access"}, "PUT", page, hide, http.StatusForbidden},
		{"an older token hides one as it could", []string{"workspaces:write", identity.ScopesAsBefore}, "PUT", page, hide, http.StatusNoContent},
		{"the rules of a private channel its person is not in", []string{"channels:write", "permissions:read"}, "GET", rules, "", http.StatusNotFound},
		{"writing them", []string{"channels:write"}, "PUT", "/api/permissions", deny, http.StatusNotFound},
		{"an older token reads them as it could", []string{"permissions:read", identity.ScopesAsBefore}, "GET", rules, "", http.StatusOK},
		{"an older token shares a computer as it could", []string{"permissions:write", identity.ScopesAsBefore}, "PUT", "/api/permissions", shareComputer(own.computer), http.StatusOK},
	} {
		for kind, token := range scopedTokens(t, c, tc.scopes...) {
			rec := c.doWith(t, token, tc.method, tc.path, tc.body)
			assert.Equal(t, tc.want, rec.Code, "%s (%s): %s", tc.name, kind, rec.Body.String())
		}
	}
}

// TestScopedTokens_ListWhatARuleNamingTheirPersonGivesOnlyWithItsScope: a rule that lets the person into a doc's thread by
// name says nothing of a token without docs:thread.
func TestScopedTokens_ListWhatARuleNamingTheirPersonGivesOnlyWithItsScope(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	require.NoError(t, c.f.store.Access.Set(t.Context(), "doc", c.f.doc, uReader, permissions.SetOf(permissions.DocsRead, permissions.DocsThread), permissions.Set{}))
	_, err := c.f.svc.chatSvc.GetOrCreateDocThread(identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true}), wsDefault, c.f.doc, uOwner)
	require.NoError(t, err)
	lists := func(scopes ...string) map[string]string {
		tokens := scopedTokens(t, c, scopes...)
		_, err := c.f.db.ExecContext(t.Context(), `UPDATE automations SET created_by = ?1; UPDATE integration_installs SET created_by = ?1`, uReader)
		require.NoError(t, err)
		for kind, token := range tokens {
			rec := c.doWith(t, token, http.MethodGet, "/api/chat/conversations?limit=50&workspace_id="+wsDefault, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			tokens[kind] = rec.Body.String()
		}
		return tokens
	}
	for kind, listed := range lists("chat:read") {
		assert.NotContains(t, listed, c.f.doc, kind)
	}
	for kind, listed := range lists("chat:read", "docs:read", "docs:thread") {
		assert.Contains(t, listed, c.f.doc, kind)
	}
}

// TestInvitations_ARoleStoringAGonePermissionIsStillGiven: a permission the catalog dropped gives nothing, so nobody lacks
// it, the Owner least of all, and a link made before it went still opens.
func TestInvitations_ARoleStoringAGonePermissionIsStillGiven(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	_, err := c.f.db.ExecContext(t.Context(), `UPDATE instance_settings SET instance_url = 'https://nexul.example.com';
		UPDATE roles SET permissions = '["pages:read","tickets:read"]' WHERE id = 'role-lite'`)
	require.NoError(t, err)
	rec := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/invitations", `{"grants":[{"workspace_id":"`+wsDefault+`","role_ids":["role-lite"]}],"expires_in_days":1}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	link := decodeBody[struct {
		URL string `json:"url"`
	}](t, rec).URL
	_, token, _ := strings.Cut(link, "#")
	require.NotEmpty(t, token, rec.Body.String())
	opened := c.doWith(t, "", http.MethodPost, "/api/invitations/preview", `{"token":"`+token+`"}`)
	assert.Equal(t, http.StatusOK, opened.Code, opened.Body.String())
}
