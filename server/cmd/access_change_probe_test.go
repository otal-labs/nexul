package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// accessProbe is the server wired as serve wires it, over one counted database, with a token per person and an
// audience whose memo lasts the whole test, as the live hub's does.
type accessProbe struct {
	t        *testing.T
	h        http.Handler
	f        permFixture
	st       *testutil.Statements
	audience live.Audience
	tokens   map[string]string
}

func newAccessProbe(t *testing.T) *accessProbe {
	t.Helper()
	return accessProbeUntil(t.Context(), t)
}

// accessProbeUntil is newAccessProbe over a server whose loops end with ctx.
func accessProbeUntil(ctx context.Context, t *testing.T) *accessProbe {
	t.Helper()
	db, st := countedDB(t)
	h, store, svc := routerUntil(ctx, t, db, slog.New(slog.DiscardHandler), func(*config.Config) {})
	p := &accessProbe{t: t, h: h, st: st, f: seedPermFixture(t, db, svc, store), audience: memoizedAudience(svc), tokens: map[string]string{}}
	for _, user := range people {
		raw, _, err := svc.authSvc.MintPAT(t.Context(), user, "probe")
		require.NoError(t, err)
		p.tokens[user] = raw
	}
	return p
}

// probed is one thing a person may or may not read: the request that fetches it and the frame that names it.
type probed struct {
	path    string
	topic   string
	payload any
}

// sees is whether user reads r on the very next request and on the very next frame; the two must agree.
func (p *accessProbe) sees(user string, r probed) bool {
	p.t.Helper()
	code := callAPI(p.t, p.h, http.MethodGet, r.path, p.tokens[user], "").Code
	raw, err := json.Marshal(r.payload)
	require.NoError(p.t, err)
	frame := p.audience(r.topic, json.RawMessage(raw))(identity.WithActor(context.Background(), identity.Actor{ID: user}))
	require.Equal(p.t, code == http.StatusOK, frame, "%s: the request answered %d and the frame %v", r.path, code, frame)
	return frame
}

func (p *accessProbe) rule(resourceType, id string, to access.Targets, action permissions.Action, state string) func() {
	return func() {
		p.t.Helper()
		require.NoError(p.t, p.f.svc.accessSvc.SetRules(as(uOwner), uOwner, resourceType, []string{id}, to, []permissions.Action{action}, state))
	}
}

func person(user string) access.Targets { return access.Targets{UserIDs: []string{user}} }

// TestIntegration_AnAccessChangeShowsOnTheVeryNextRequestAndFrame walks each way what a person may read changes and
// holds the first request and the first live frame after it to the new answer. One server and one audience memo serve
// every case in turn, so an answer kept past any of these writes fails the case after it.
func TestIntegration_AnAccessChangeShowsOnTheVeryNextRequestAndFrame(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	s, f := p.f.svc, p.f
	ctx := t.Context()
	owner := as(uOwner)

	ticket := probed{"/api/tickets/" + f.ticket.ID, tickets.TopicUpdated, tickets.UpdatedEvent{Ticket: *f.ticket}}
	doc := probed{"/api/docs/" + f.doc, docs.TopicUpdated, docs.UpdatedEvent{Doc: docs.Doc{ID: f.doc, ProjectID: pGeneral}}}
	folder, err := s.docsSvc.CreateFolder(owner, pGeneral, "", "Runbooks")
	require.NoError(t, err)
	filed, err := s.docsSvc.Create(owner, pGeneral, "Restart the gateway", "Steps.")
	require.NoError(t, err)
	home := filed.FolderID
	_, err = s.docsSvc.MoveToFolder(owner, filed.ID, folder.ID)
	require.NoError(t, err)
	folderDoc := probed{"/api/docs/" + filed.ID, docs.TopicUpdated, docs.UpdatedEvent{Doc: docs.Doc{ID: filed.ID, ProjectID: pGeneral}}}
	stack := probed{"/api/stacks/" + f.stack, deploy.TopicStackUpdated, deploy.StackEvent{Stack: deploy.Stack{ID: f.stack, ProjectID: pGeneral}}}
	channel := probed{"/api/chat/conversations/" + f.channel.ID + "/messages", chat.TopicMessageCreated, map[string]any{"message": map[string]string{"conversation_id": f.channel.ID}}}
	private, err := s.chatSvc.CreatePrivateChannel(ctx, wsDefault, uOwner, "leads", chat.KindChannel, []string{uWriter})
	require.NoError(t, err)
	closed := probed{"/api/chat/conversations/" + private.ID + "/messages", chat.TopicMessageCreated, map[string]any{"message": map[string]string{"conversation_id": private.ID}}}

	// The instance's own workspace is never archived, so the archive case has one of its own.
	second, err := s.tenancySvc.Create(owner, uOwner, "Globex")
	require.NoError(t, err)
	ops, err := s.workspaceSvc.Create(owner, second.ID, "Operations", "OPS", workspace.ProjectIcon(""))
	require.NoError(t, err)
	filedThere, err := s.ticketsSvc.Create(owner, ops.ID, "Rotate the keys", "", "", "")
	require.NoError(t, err)
	elsewhere := probed{"/api/tickets/" + filedThere.ID, tickets.TopicUpdated, tickets.UpdatedEvent{Ticket: *filedThere}}

	readerRole := grant("tickets:read", "stacks:read", "deploys:read", "topology:read", "docs:read", "memories:read", "dns:read",
		"connectors:read", "reviews:read", "repos:read").With(permissions.ChannelsPost)
	setRole := func(perms permissions.Set) func() {
		return func() {
			_, err := s.rolesSvc.Update(owner, wsDefault, "role-reader", uOwner, "Reader", nil, perms, nil, nil)
			require.NoError(t, err)
		}
	}
	roles := func(user string, roleIDs ...string) func() {
		return func() { require.NoError(t, s.tenancySvc.SetMemberRoles(owner, uOwner, wsDefault, user, roleIDs...)) }
	}
	type step struct {
		what string
		do   func()
		sees bool
	}
	cases := []struct {
		name  string
		who   string
		r     probed
		first bool
		steps []step
	}{
		{"a role's permissions edited", uReader, ticket, true, []step{
			{"the role loses tickets:read", setRole(grant("docs:read")), false},
			{"the role gets it back", setRole(readerRole), true},
		}},
		{"a role taken from a member", uReader, ticket, true, []step{
			{"the role taken", roles(uReader, "role-plain"), false},
			{"the role given back", roles(uReader, "role-reader"), true},
		}},
		{"a member removed from the workspace", uReader, ticket, true, []step{
			{"removed", func() { require.NoError(t, s.tenancySvc.RemoveMember(owner, uOwner, wsDefault, uReader)) }, false},
			{"added again", func() { require.NoError(t, s.tenancySvc.AddMember(owner, uOwner, wsDefault, uReader, "role-reader")) }, true},
		}},
		{"a member removed from a project", uReader, ticket, true, []step{
			{"denied In this project", p.rule("project", pGeneral, person(uReader), permissions.ProjectsOpen, access.StateDeny), false},
			{"the rule removed", p.rule("project", pGeneral, person(uReader), permissions.ProjectsOpen, access.StateFallback), true},
		}},
		{"a project hidden from a role", uReader, ticket, true, []step{
			{"the role no longer listed", p.rule("project", pGeneral, access.Targets{RoleIDs: []string{"role-reader"}}, permissions.ProjectsOpen, access.StateFallback), false},
			{"listed again", p.rule("project", pGeneral, access.Targets{RoleIDs: []string{"role-reader"}}, permissions.ProjectsOpen, access.StateAllow), true},
		}},
		{"a rule on a project", uPlain, ticket, false, []step{
			{"added: allow", p.rule("project", pGeneral, person(uPlain), permissions.TicketsRead, access.StateAllow), true},
			{"changed: deny", p.rule("project", pGeneral, person(uPlain), permissions.TicketsRead, access.StateDeny), false},
			{"changed: allow", p.rule("project", pGeneral, person(uPlain), permissions.TicketsRead, access.StateAllow), true},
			{"removed", p.rule("project", pGeneral, person(uPlain), permissions.TicketsRead, access.StateFallback), false},
		}},
		{"a rule on a doc", uReader, doc, true, []step{
			{"added: deny", p.rule("doc", f.doc, person(uReader), permissions.DocsRead, access.StateDeny), false},
			{"changed: allow", p.rule("doc", f.doc, person(uReader), permissions.DocsRead, access.StateAllow), true},
			{"changed: deny", p.rule("doc", f.doc, person(uReader), permissions.DocsRead, access.StateDeny), false},
			{"removed", p.rule("doc", f.doc, person(uReader), permissions.DocsRead, access.StateFallback), true},
		}},
		{"a rule on a folder", uReader, folderDoc, true, []step{
			{"added: deny", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateDeny), false},
			{"changed: allow", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateAllow), true},
			{"changed: deny", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateDeny), false},
			{"removed", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateFallback), true},
		}},
		{"a doc moved out of a folder that denies its reader", uReader, folderDoc, true, []step{
			{"the folder denies", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateDeny), false},
			{"the doc moved out", func() {
				_, err := s.docsSvc.MoveToFolder(owner, filed.ID, home)
				require.NoError(t, err)
			}, true},
			{"the rule removed", p.rule("folder", folder.ID, person(uReader), permissions.DocsRead, access.StateFallback), true},
		}},
		{"a rule on a stack", uReader, stack, true, []step{
			{"added: deny", p.rule("stack", f.stack, person(uReader), permissions.StacksRead, access.StateDeny), false},
			{"changed: allow", p.rule("stack", f.stack, person(uReader), permissions.StacksRead, access.StateAllow), true},
			{"changed: deny", p.rule("stack", f.stack, person(uReader), permissions.StacksRead, access.StateDeny), false},
			{"removed", p.rule("stack", f.stack, person(uReader), permissions.StacksRead, access.StateFallback), true},
		}},
		{"a rule on a channel", uReader, channel, true, []step{
			{"added: deny", p.rule("channel", f.channel.ID, person(uReader), permissions.ChannelsRead, access.StateDeny), false},
			{"changed: allow", p.rule("channel", f.channel.ID, person(uReader), permissions.ChannelsRead, access.StateAllow), true},
			{"changed: deny", p.rule("channel", f.channel.ID, person(uReader), permissions.ChannelsRead, access.StateDeny), false},
			{"removed", p.rule("channel", f.channel.ID, person(uReader), permissions.ChannelsRead, access.StateFallback), true},
		}},
		{"a private channel's membership", uReader, closed, false, []step{
			{"added", func() {
				_, err := s.chatSvc.AddChannelMembers(owner, private.ID, []string{uReader})
				require.NoError(t, err)
			}, true},
			{"removed", func() {
				_, err := s.chatSvc.RemoveChannelMembers(owner, private.ID, []string{uReader})
				require.NoError(t, err)
			}, false},
		}},
		{"a workspace archived", uOwner, elsewhere, true, []step{
			{"archived", func() {
				_, err := s.tenancySvc.Archive(owner, uOwner, second.ID)
				require.NoError(t, err)
			}, false},
			{"restored", func() {
				_, err := s.tenancySvc.Restore(owner, uOwner, second.ID)
				require.NoError(t, err)
			}, true},
		}},
	}
	for _, tc := range cases {
		require.Equal(t, tc.first, p.sees(tc.who, tc.r), "%s: before anything changed", tc.name)
		for _, st := range tc.steps {
			st.do()
			assert.Equal(t, st.sees, p.sees(tc.who, tc.r), "%s: %s", tc.name, st.what)
		}
	}
}

// TestIntegration_MembershipOfAPrivateChannelIsReadOnEveryCheck: who is in a private channel is never memoised, so
// each request and each frame reads the participants again, with nothing written in between.
func TestIntegration_MembershipOfAPrivateChannelIsReadOnEveryCheck(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	private, err := p.f.svc.chatSvc.CreatePrivateChannel(t.Context(), wsDefault, uOwner, "leads", chat.KindChannel, []string{uWriter})
	require.NoError(t, err)
	closed := probed{"/api/chat/conversations/" + private.ID + "/messages", chat.TopicMessageCreated, map[string]any{"message": map[string]string{"conversation_id": private.ID}}}
	require.True(t, p.sees(uWriter, closed))
	for range 2 {
		p.st.Reset()
		require.True(t, p.sees(uWriter, closed))
		assert.GreaterOrEqual(t, reads(p.st, "conversation_participants"), 2, "once for the request and once for the frame")
	}
}

// reads is how many statements since the last Reset read table.
func reads(st *testutil.Statements, table string) int {
	n := 0
	for _, text := range st.Texts() {
		if strings.Contains(text, table) {
			n++
		}
	}
	return n
}

// socketOf opens the live socket the way a browser does, with a ticket for token: what is published while it opens is
// held for it, where a bare token in the query would miss that.
func (p *accessProbe) socketOf(srv *httptest.Server, token string) *websocket.Conn {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 5*time.Second)
	defer cancel()
	ticket, err := p.f.svc.authSvc.MintSocketTicket(token)
	require.NoError(p.t, err)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events?ticket="+ticket, nil)
	require.NoError(p.t, err)
	p.t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	return conn
}

// hears retitles the fixture's ticket and reports whether conn is sent that edit's frame; false is a socket that was
// closed before it. A frame older than the edit is skipped.
func (p *accessProbe) hears(conn *websocket.Conn, title string) bool {
	p.t.Helper()
	_, err := p.f.svc.ticketsSvc.UpdateTicket(as(uOwner), p.f.ticket.ID, title, "")
	require.NoError(p.t, err)
	ctx, cancel := context.WithTimeout(p.t.Context(), 30*time.Second)
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			require.NoError(p.t, ctx.Err(), "neither the edit's frame nor a close reached the socket")
			return false
		}
		if strings.Contains(string(data), title) {
			return true
		}
	}
}

// TestIntegration_AnEndedSignInIsReadOnEveryRequestAndClosesItsLiveSocket: an account's state, a session and a token
// are read on every request, never memoised, so the request after one ends is refused; and a live socket opened with
// it, which is checked only when it opens, is closed before the next frame instead of being sent it.
func TestIntegration_AnEndedSignInIsReadOnEveryRequestAndClosesItsLiveSocket(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	s := p.f.svc
	ctx := t.Context()
	srv := httptest.NewServer(p.h)
	t.Cleanup(srv.Close)
	session := func(user string) (raw, id string) {
		raw, err := s.authSvc.CreateSession(ctx, user)
		require.NoError(t, err)
		_, ses, err := s.authSvc.AuthenticateSession(ctx, raw, "")
		require.NoError(t, err)
		return raw, ses.ID
	}
	token := func(user string) (raw, id string) {
		raw, pat, err := s.authSvc.MintPAT(ctx, user, "socket")
		require.NoError(t, err)
		return raw, pat.ID
	}
	ticketPath := "/api/tickets/" + p.f.ticket.ID
	ownerSession, _ := session(uOwner)

	cases := []struct {
		name string
		// open signs someone in and returns their bearer and the table every request reads it from.
		open func() (raw, table string, end func())
	}{
		{"an account disabled", func() (string, string, func()) {
			raw, _ := session(uReader)
			return raw, "FROM users", func() {
				require.NoError(t, s.authSvc.DisableAccount(as(uOwner), uOwner, uReader))
				t.Cleanup(func() { require.NoError(t, s.authSvc.ReactivateAccount(as(uOwner), uOwner, uReader)) })
			}
		}},
		{"a session signed out", func() (string, string, func()) {
			raw, id := session(uWriter)
			return raw, "FROM sessions", func() { require.NoError(t, s.authSvc.SignOutSession(ctx, uWriter, id)) }
		}},
		{"a token revoked", func() (string, string, func()) {
			raw, id := token(uOverwrite)
			return raw, "personal_access_tokens", func() { require.NoError(t, s.authSvc.RevokePAT(ctx, uOverwrite, id)) }
		}},
		{"a token given ask-first tools, which holds it to MCP", func() (string, string, func()) {
			raw, id := token(uOwner)
			return raw, "personal_access_tokens", func() {
				rec := callAPI(t, p.h, http.MethodPatch, "/api/auth/tokens/"+id, ownerSession, `{"ask_tools":["ticket_delete"]}`)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			}
		}},
		{"a token held to projects, which holds it to MCP", func() (string, string, func()) {
			raw, id := token(uOwner)
			return raw, "personal_access_tokens", func() {
				rec := callAPI(t, p.h, http.MethodPatch, "/api/auth/tokens/"+id, ownerSession, fmt.Sprintf(`{"project_ids":[%q]}`, pGeneral))
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			}
		}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, table, end := tc.open()
			for range 2 {
				p.st.Reset()
				require.Equal(t, http.StatusOK, callAPI(t, p.h, http.MethodGet, ticketPath, raw, "").Code)
				assert.Positive(t, reads(p.st, table), "every request reads the sign-in again")
			}
			conn := p.socketOf(srv, raw)
			require.True(t, p.hears(conn, fmt.Sprintf("Heard while signed in %d", i)))

			end()

			assert.Equal(t, http.StatusUnauthorized, callAPI(t, p.h, http.MethodGet, ticketPath, raw, "").Code, "the very next request")
			assert.False(t, p.hears(conn, fmt.Sprintf("Edited after the sign-in ended %d", i)), "the very next frame")
		})
	}
}

// TestIntegration_ATokensProjectsAreReadOnEveryCall: the projects a token is held to are read with the token on each
// MCP call, so a change of scope shows on the very next one.
func TestIntegration_ATokensProjectsAreReadOnEveryCall(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	s := p.f.svc
	ctx := t.Context()
	other, err := s.workspaceSvc.Create(as(uOwner), wsDefault, "Billing", "BIL", workspace.ProjectIcon(""))
	require.NoError(t, err)
	ownerSession, err := s.authSvc.CreateSession(ctx, uOwner)
	require.NoError(t, err)
	raw, pat, err := s.authSvc.MintPAT(ctx, uOwner, "scoped", other.ID)
	require.NoError(t, err)
	readsTicket := func() bool {
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ticket_get","arguments":{"id":%q}}}`, p.f.ticket.ID)
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+raw)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		p.h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return !strings.Contains(rec.Body.String(), `"isError":true`)
	}

	assert.False(t, readsTicket(), "held to another project")
	rec := callAPI(t, p.h, http.MethodPatch, "/api/auth/tokens/"+pat.ID, ownerSession, fmt.Sprintf(`{"project_ids":[%q]}`, pGeneral))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, readsTicket(), "held to the ticket's project")
	rec = callAPI(t, p.h, http.MethodPatch, "/api/auth/tokens/"+pat.ID, ownerSession, fmt.Sprintf(`{"project_ids":[%q]}`, other.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, readsTicket(), "held to the other project again")
}

// TestIntegration_ViewingAsSomeoneLastsOneRequest: a view is asked for by each request's own headers and nothing of it
// is kept, so the request after one that viewed as a member is the Owner's own again.
func TestIntegration_ViewingAsSomeoneLastsOneRequest(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	raw, err := p.f.svc.authSvc.CreateSession(t.Context(), uOwner)
	require.NoError(t, err)
	get := func(as string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/tickets/"+p.f.ticket.ID, nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		if as != "" {
			req.Header.Set(headerViewAsUser, as)
			req.Header.Set(headerViewAsWorkspace, wsDefault)
		}
		rec := httptest.NewRecorder()
		p.h.ServeHTTP(rec, req)
		return rec.Code
	}

	assert.Equal(t, http.StatusOK, get(""))
	assert.Equal(t, http.StatusForbidden, get(uPlain), "viewed as a member who cannot read tickets")
	assert.Equal(t, http.StatusOK, get(""), "the view ended with its request")
	assert.Equal(t, http.StatusOK, get(uReader), "viewed as a member who can")
}

// TestIntegration_LicenseAndSingleSignOnAreReadOnEveryRequest: what the license unlocks and whether single sign-on is
// the only way in are read by each request that asks, with nothing kept between two of them.
func TestIntegration_LicenseAndSingleSignOnAreReadOnEveryRequest(t *testing.T) {
	t.Parallel()
	p := newAccessProbe(t)
	for path, table := range map[string]string{"/api/instance/license": "license_key", "/api/instance/sso": "sso_settings", "/api/auth/sso": "sso_settings"} {
		for range 2 {
			p.st.Reset()
			require.Equal(t, http.StatusOK, callAPI(t, p.h, http.MethodGet, path, p.tokens[uOwner], "").Code, path)
			assert.Positive(t, reads(p.st, table), "%s reads %s on every request", path, table)
		}
	}
}
