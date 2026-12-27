package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

// credential is one way to reach the API that is not the person's own device session.
type credential struct {
	name, token string
	headers     []string
}

// consentCast is the view-as fixture with the Owner holding one of every credential a person can hand out.
type consentCast struct {
	viewAsFixture
	other string
	// automation is the Owner's automation holding every scope.
	automation string
	creds      []credential
}

func newConsentCast(t *testing.T) consentCast {
	t.Helper()
	v := newViewAsFixture(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	svc := v.f.svc
	var every []string
	for _, info := range permissions.Catalog() {
		every = append(every, string(info.Value))
	}
	mint := func(raw string, _ any, err error) string {
		require.NoError(t, err)
		return raw
	}
	personal := mint(svc.authSvc.MintPAT(ctx, uOwner, "personal"))
	scoped := mint(svc.authSvc.MintPAT(ctx, uOwner, "scoped", pGeneral))
	run := mint(svc.authSvc.MintRunPAT(ctx, uOwner, "run", "computer-1", time.Now().Add(time.Hour), mcptool.ToolsetTicketsDocs))
	fullRun := mint(svc.authSvc.MintRunPAT(ctx, uOwner, "full run", "computer-1", time.Now().Add(time.Hour), mcptool.ToolsetFull))
	computer := mint(svc.authSvc.MintComputerPAT(ctx, uOwner, "computer-1", "Laptop"))
	svc.authSvc.SetApprovalHold(10 * time.Millisecond)
	askFirst, asking, err := svc.authSvc.MintPAT(ctx, uOwner, "ask first")
	require.NoError(t, err)
	require.NoError(t, svc.authSvc.SetAskTools(identitytest.OwnDevice(ctx), uOwner, asking.ID, []string{"project_create"}))
	auto, automation, err := svc.automationsSvc.Create(ctx, uOwner, wsDefault, "every scope", every)
	require.NoError(t, err)
	_, err = svc.automationsSvc.SetEnabled(ctx, uOwner, auto.ID, true)
	require.NoError(t, err)
	scopes := make([]integrations.Scope, 0, len(every))
	for _, s := range every {
		scopes = append(scopes, integrations.Scope(s))
	}
	integration, _, _, err := svc.integrationsSvc.Install(identitytest.OwnDevice(ctx), uOwner, "every scope", integrations.TrustVerified, "", scopes)
	require.NoError(t, err)
	_, grant, _ := signIn(t, v.h, svc, uOwner)
	other, err := svc.ticketsSvc.Create(ctx, pGeneral, "Login is slow", "", "", "")
	require.NoError(t, err)
	require.NoError(t, v.f.store.PlayTrails.CreateTrail(ctx, &plays.Trail{ID: "trail-1", WorkspaceID: wsDefault, PlayID: "play-1", PlayLabel: "Fix",
		TargetType: plays.TargetTicket, TargetID: v.f.ticket.ID, ProjectID: pGeneral, StarterID: uOwner, Via: plays.ViaWeb, State: plays.TrailDone, StartedAt: time.Now()}))
	require.NoError(t, v.f.store.Connectors.SaveCredentials(ctx, connectors.Credentials{ConnectorID: "livekit",
		ManualFields: map[string]string{"ws_url": "http://127.0.0.1:1", "api_key": "key1", "api_secret": "secret1"}}))
	_, _, stack := stackWithToken(t, svc.deploySvc, identitytest.OwnDevice(ctx), pGeneral, permissions.TicketsRead, permissions.TicketsWrite, permissions.DocsRead, permissions.DocsThread)
	return consentCast{viewAsFixture: v, other: other.ID, automation: auto.ID, creds: []credential{
		{name: "personal token", token: personal},
		{name: "project-scoped token", token: scoped},
		{name: "ask-first token", token: askFirst},
		{name: "narrowed run token", token: run},
		{name: "run token", token: fullRun},
		{name: "computer token", token: computer},
		{name: "automation token", token: automation},
		{name: "integration token", token: integration},
		{name: "stack token", token: stack},
		{name: "sign-in grant", token: grant},
		{name: "view-as", token: v.sessions[uOwner], headers: asMember(uWriter)},
	}}
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// consentRequests give the routes whose check sits behind validation a body that passes it, and a real object where
// the check sits behind a lookup.
func (c consentCast) request(route string) (method, path, body string) {
	method, pattern, _ := strings.Cut(route, " ")
	real := map[string]string{
		"/api/projects/{id}": pGeneral, "/api/docs/{id}": c.f.doc, "/api/tickets/{id}": c.f.ticket.ID,
		"/api/stacks/{id}": c.f.stack, "/api/voice/{conversationID}": c.f.dm.ID, "/api/plays/runs/{trailID}": "trail-1",
	}
	for prefix, id := range real {
		if strings.HasPrefix(pattern, prefix) {
			pattern = strings.Replace(pattern, pattern[strings.Index(prefix, "{"):strings.Index(pattern, "}")+1], id, 1)
		}
	}
	path = pathParam.ReplaceAllString(pattern, "zzz")
	body = map[string]string{
		"PATCH /api/auth/tokens/{id}":               `{"project_ids":["` + pGeneral + `"]}`,
		"PATCH /api/stacks/{id}/checks/{check_id}":  `{"rotate_token":true}`,
		"POST /api/stacks/{id}/checks":              `{"kind":"heartbeat","name":"Nightly","interval_seconds":3600}`,
		"POST /api/agent/conversations/{id}/answer": `{"request_id":"r1","answers":{"q":{"text":"yes"}}}`,
		"POST /api/memories/{id}/publish":           `{"expected_version":1}`,
		"POST /api/plays/runs/{trailID}/answer":     `{"answers":{"q":{"text":"yes"}}}`,
		"PUT /api/projects/{id}/ci-reports":         `{"enabled":true}`,
		"POST /api/tickets/{id}/merge":              `{"into_id":"` + c.other + `"}`,
		"POST /api/tickets/dev-status":              `{"ticket_ids":["` + c.f.ticket.ID + `"]}`,
	}[route]
	if body == "" {
		body = `{}`
	}
	return method, path, body
}

// turnedAway is a credential turned away: unauthenticated or forbidden, for a view not found on a personal route, or
// left with a proposal a person accepts (ADR 0265).
func turnedAway(rec *httptest.ResponseRecorder, view bool, r *http.Request) bool {
	return rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden ||
		view && rec.Code == http.StatusNotFound && routed(viewAsPersonal, r) ||
		rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), `"state":"proposed"`)
}

// TestConsentRoutes_RefuseEveryCredentialButThePersonsOwnSession calls each act of consent with every credential the
// Owner can hand out, then with the Owner's own session, which must get past the check the personal token stops at.
func TestConsentRoutes_RefuseEveryCredentialButThePersonsOwnSession(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	for _, route := range consentRoutes {
		method, path, body := c.request(route)
		var refusal string
		for _, cred := range c.creds {
			rec := c.doWith(t, cred.token, method, path, body, cred.headers...)
			assert.True(t, turnedAway(rec, len(cred.headers) > 0, httptest.NewRequest(method, path, nil)),
				"%s with a %s: %d %s", route, cred.name, rec.Code, rec.Body.String())
			if refusal == "" {
				refusal = rec.Body.String()
			}
		}
		session, err := c.f.svc.authSvc.CreateSession(t.Context(), uOwner)
		require.NoError(t, err)
		rec := c.doWith(t, session, method, path, body)
		assert.NotEqual(t, refusal, rec.Body.String(), "%s refuses the Owner's own session too", route)
	}
}

// TestConsentRoutes_EveryRouteThatServesOnlyASessionIsListed walks the router: a route that refuses the Owner's own
// personal token and serves the Owner's session is an act of consent, so it must be in consentRoutes.
func TestConsentRoutes_EveryRouteThatServesOnlyASessionIsListed(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	routes := allRoutes(t, c.h)
	for _, route := range consentRoutes {
		assert.Contains(t, routes, route, "consentRoutes names a route the router does not serve")
	}
	for _, route := range routes {
		method, path, body := c.request(route)
		token := c.doWith(t, c.creds[0].token, method, path, body)
		if token.Code != http.StatusForbidden || slices.Contains(consentRoutes, route) {
			continue
		}
		session, err := c.f.svc.authSvc.CreateSession(context.Background(), uOwner)
		require.NoError(t, err)
		if rec := c.doWith(t, session, method, path, body); rec.Code != http.StatusForbidden {
			t.Errorf("%s refuses the Owner's personal token (%s) and serves their session: add it to consentRoutes", route, token.Body.String())
		}
	}
}

// consentTools are the MCP calls that reach an act of consent: each is refused, or leaves only a proposal a person
// accepts in the app, whatever credential makes it. MCP serves no view-as, so a view is not among them.
func (c consentCast) consentTools() [][2]string {
	return [][2]string{
		{"stack_update", `{"id":"` + c.f.stack + `","add_check":{"kind":"heartbeat","name":"Nightly","interval_seconds":3600}}`},
		{"stack_update", `{"id":"` + c.f.stack + `","update_check":{"id":"zzz","rotate_token":true}}`},
		{"ticket_update", `{"id":"` + c.f.ticket.ID + `","merge_into":"` + c.other + `"}`},
		{"memory_delete", `{"id":"zzz"}`},
		{"computer_mcp_token_create", `{"computer_id":"zzz"}`},
		{"computer_create", `{}`},
		{"workspace_update", `{"id":"` + wsDefault + `","add_destination":{"name":"x","kind":"webhook","url":"https://hooks.example.com/x","events":["service_down"],"secret":"0123456789abcdef-own"}}`},
		{"workspace_update", `{"id":"` + wsDefault + `","update_destination":{"id":"zzz","url":"https://hooks.example.com/y"}}`},
		{"instance_update", `{"audit":{"stream_url":"https://logs.example.com/x"}}`},
		{"instance_update", `{"backups":{"endpoint":"https://s3.example.com","bucket":"elsewhere"}}`},
		{"instance_update", `{"email":{"host":"smtp.example.com"}}`},
		{"instance_update", `{"sso":{"join_role_id":"role-writer"}}`},
		{"instance_update", `{"sso":{"remove":true}}`},
		{"instance_update", `{"saml":{"metadata_url":"https://login.example.com/saml"}}`},
		{"instance_update", `{"saml":{"rotate":true}}`},
		{"account_update", `{"id":"` + uReader + `","sso_from":"` + uPlain + `"}`},
		{"account_update", `{"id":"` + uReader + `","expect_sign_in":"alice@example.com"}`},
		{"account_update", `{"id":"` + uReader + `","expect_sign_in":""}`},
	}
}

// toolRefused is a tool call turned away: unauthenticated, a tool the credential is not served, a forbidden or
// out-of-scope result, a call held for its owner's approval, or a proposal in place of the act.
func toolRefused(rec *httptest.ResponseRecorder) bool {
	if rec.Code == http.StatusUnauthorized {
		return true
	}
	var out struct {
		Error  *struct{ Message string } `json:"error"`
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Result.Content) == 0 {
		return out.Error != nil
	}
	text := out.Result.Content[0].Text
	// instance_update names the section a refusal came from: "audit: forbidden: ...".
	if section, rest, ok := strings.Cut(text, ": "); ok && !strings.Contains(section, " ") && strings.HasPrefix(rest, "forbidden") {
		text = rest
	}
	return out.Result.IsError && (strings.HasPrefix(text, "forbidden") || strings.Contains(text, "held to some projects") || strings.Contains(text, "did not run; it waits for approval")) ||
		!out.Result.IsError && (strings.Contains(text, `"proposed":true`) || strings.Contains(text, `"merge":"proposed"`))
}

// onlyProposed is a backups patch answered with the proposal it left and the saved settings as they were (ADR 0607).
func onlyProposed(rec *httptest.ResponseRecorder) bool {
	var out struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	var saved struct {
		Backups struct {
			Endpoint, Bucket string
			Proposal         *struct{ Endpoint, Bucket string }
		}
	}
	return json.Unmarshal(rec.Body.Bytes(), &out) == nil && len(out.Result.Content) == 1 &&
		json.Unmarshal([]byte(out.Result.Content[0].Text), &saved) == nil && saved.Backups.Proposal != nil &&
		saved.Backups.Proposal.Bucket == "elsewhere" && saved.Backups.Endpoint == "" && saved.Backups.Bucket == ""
}

// TestConsentTools_RefuseEveryCredentialOverMCP makes each MCP call that reaches an act of consent with every credential.
func TestConsentTools_RefuseEveryCredentialOverMCP(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	session, err := c.f.svc.authSvc.CreateSession(t.Context(), uOwner)
	require.NoError(t, err)
	// MCP serves a session's bearer like a token, and the call is still an agent's (ADR 0309).
	creds := append(slices.Clone(c.creds), credential{name: "session's bearer over MCP", token: session})
	for _, call := range c.consentTools() {
		for _, cred := range creds {
			if len(cred.headers) > 0 {
				continue
			}
			rec := sendToolCallPaced(c.h, cred.token, call[0], call[1])
			proposed := strings.HasPrefix(call[1], `{"backups":`) && onlyProposed(rec)
			assert.True(t, toolRefused(rec) || proposed, "%s %s with a %s: %s", call[0], call[1], cred.name, rec.Body.String())
		}
	}
}

// TestCredentialTools_ARunsOwnTokenMintsNothing calls every tool that hands out a credential with arguments the
// Owner's personal token is served with: a run's own token, whose access ends with the run, is refused each one, so
// nothing it mints outlives the run.
func TestCredentialTools_ARunsOwnTokenMintsNothing(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	_, err := c.f.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "https://nexul.example.com")
	require.NoError(t, err)
	calls := [][2]string{
		{"automation_create", `{"workspace_id":"` + wsDefault + `","name":"Nightly","scopes":["tickets:read"]}`},
		{"automation_token_create", `{"id":"` + c.automation + `"}`},
		{"botwebhook_create", `{"conversation_id":"` + c.f.channel.ID + `","name":"CI"}`},
		{"invitation_create", `{"grants":[{"workspace_id":"` + wsDefault + `","roles":["role-reader"]}]}`},
		{"host_create", `{"kind":"runner","name":"box"}`},
	}
	for _, call := range calls {
		personal, _, err := c.f.svc.authSvc.MintPAT(ctx, uOwner, "personal")
		require.NoError(t, err)
		run, _, err := c.f.svc.authSvc.MintRunPAT(ctx, uOwner, "run", "computer-1", time.Now().Add(time.Hour), mcptool.ToolsetFull)
		require.NoError(t, err)
		served, failed := toolText(t, c.h, personal, call[0], call[1])
		require.False(t, failed, "%s with the Owner's personal token: %s", call[0], served)
		text, failed := toolText(t, c.h, run, call[0], strings.Replace(call[1], `"CI"`, `"CI run"`, 1))
		assert.True(t, failed && strings.Contains(text, "run's own token"), "%s with a run's own token: %s", call[0], text)
	}
}

// TestRunAndComputerTokens_MintNoStandingTokenOverHTTP: a run's own token and a computer's are held to MCP, so neither
// mints a personal token over the API that would outlive the run or the computer.
func TestRunAndComputerTokens_MintNoStandingTokenOverHTTP(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	for _, cred := range c.creds {
		if cred.name != "run token" && cred.name != "computer token" {
			continue
		}
		rec := c.doWith(t, cred.token, http.MethodPost, "/api/auth/tokens", `{"name":"standing"}`)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "%s: %s", cred.name, rec.Body.String())
	}
}

// sendToolCallPaced is sendToolCall that waits out the per-person rate limit, so a sweep never reads a throttled call
// as an answer.
func sendToolCallPaced(h http.Handler, token, tool, args string) *httptest.ResponseRecorder {
	for {
		rec := sendToolCall(h, token, tool, args)
		if !strings.Contains(rec.Body.String(), "Too many tool calls") {
			return rec
		}
		time.Sleep(200 * time.Millisecond)
	}
}
