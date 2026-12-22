package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

// TestTeamSessions_OnlyTheOwnersSwitchShowsThem: alice's sessions reach the workspace Owner and a role holding every bit
// only while she shows them, over HTTP and MCP alike, no token of hers or theirs throws the switch, and the frame that
// announces one reaches exactly those whose list has it.
func TestTeamSessions_OnlyTheOwnersSwitchShowsThem(t *testing.T) {
	t.Parallel()
	c, db := newPrivacyCast(t)
	id, _ := addComputer(t, c, "Alice laptop")
	_, err := db.ExecContext(t.Context(), `
INSERT INTO projects (id, name, workspace_id, position, created_at, updated_at) VALUES ('p-shop', 'Shop', 'workspace-default', 8, 1, 1), ('p-secret', 'Secret', 'workspace-default', 9, 1, 1);
INSERT INTO pairing_project_checkouts (user_id, project_id, computer_id, repository, harness_project_id) VALUES ('u-alice', 'p-shop', '`+id+`', '', 't3-shop'), ('u-alice', 'p-secret', '`+id+`', '', 't3-secret');
UPDATE pairing_computers SET kind = 't3code-v2' WHERE id = '`+id+`';
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at)
VALUES ('project', 'p-shop', 'person', 'u-alice', '["projects:open"]', '[]', 1, 1), ('project', 'p-secret', 'person', 'u-alice', '["projects:open"]', '[]', 1, 1),
 ('project', 'p-shop', 'person', 'u-carol', '["projects:open"]', '[]', 1, 1)`)
	require.NoError(t, err)
	srv := httptest.NewServer(c.h)
	t.Cleanup(srv.Close)
	toOwner, toCarol := teamFrames(t, srv, sessionOf(t, c, "u-bob")), teamFrames(t, srv, sessionOf(t, c, "u-carol"))
	c.svc.pairingSvc.PublishPresence("u-alice", id, "connected")
	for title, folder := range map[string]string{"Fix login": "t3-shop", "Buy a rival": "t3-secret"} {
		c.svc.pairingSvc.NoteSession("u-alice", id, harness.SessionUpdate{SessionID: title, Working: true, Row: harness.SessionRow{RootID: title, ByPerson: true, Title: title, ProjectID: folder}})
	}
	reads := func(token string) (string, string) {
		rec := callAPI(t, c.h, http.MethodGet, "/api/pairing/sessions", token, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.String(), callToolResult(t, c.h, token, "computer_list", `{"team_sessions":true}`)
	}
	hidden := func(why string) {
		t.Helper()
		for _, token := range []string{c.owner, c.everyBits} {
			web, agent := reads(token)
			assert.NotContains(t, web+agent, "Fix login", why)
			assert.NotContains(t, web+agent, "Buy a rival", why)
		}
	}
	hidden("off until alice shows them")

	path := "/api/pairing/computers/" + id + "/show-sessions"
	for who, token := range map[string]string{"alice's token": c.alice, "the Owner's token": c.owner} {
		assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPut, path, token, `{"on":true}`).Code, who)
	}
	assert.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodPut, path, sessionOf(t, c, "u-bob"), `{"on":true}`).Code, "the workspace Owner in a browser")
	hidden("nobody but alice switches it")

	alice := aliceSession(t, c)
	rec := callAPI(t, c.h, http.MethodPut, path, alice, `{"on":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for token, secret := range map[string]bool{c.owner: true, c.everyBits: false} {
		web, agent := reads(token)
		for surface, body := range map[string]string{"HTTP": web, "MCP": agent} {
			assert.Contains(t, body, "Fix login", surface)
			assert.Equal(t, secret, strings.Contains(body, "Buy a rival"), "a project closed to the reader, over %s", surface)
			assert.NotContains(t, body, id, "it names no computer to act on, over %s", surface)
		}
	}
	shop, secret := `{"project_ids":["p-shop"],"members_only":true}`, `{"project_ids":["p-secret"],"members_only":true}`
	assert.ElementsMatch(t, []string{shop, secret}, []string{<-toOwner, <-toOwner}, "a frame names neither the session, nor the computer, nor alice")
	assert.JSONEq(t, shop, <-toCarol)

	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPut, path, alice, `{"on":false}`).Code)
	hidden("switched off again")
	assert.ElementsMatch(t, []string{shop, secret}, []string{<-toOwner, <-toOwner}, "their open pages are told")
	assert.JSONEq(t, shop, <-toCarol)
	assert.Empty(t, toCarol, "she was never told of the project closed to her")
}

func sessionOf(t *testing.T, c privacyCast, userID string) string {
	t.Helper()
	session, err := c.svc.authSvc.CreateSession(t.Context(), userID)
	require.NoError(t, err)
	return session
}

// teamFrames is the payload of each team sessions frame an open page signed in with session receives.
func teamFrames(t *testing.T, srv *httptest.Server, session string) <-chan string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events?token="+url.QueryEscape(session), nil)
	require.NoError(t, err)
	out := make(chan string, 16)
	go func() {
		defer close(out)
		defer func() { _ = conn.CloseNow() }() //nolint:errcheck // the test is over
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var frame struct {
				Type    string          `json:"type"`
				Topic   string          `json:"topic"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(raw, &frame) == nil && (frame.Topic == pairing.TopicTeamSessionsChanged || frame.Type == pairing.TopicTeamSessionsChanged) {
				out <- string(frame.Payload)
			}
		}
	}()
	return out
}

// TestTeamSessions_MoreComputersCostNoMoreStatements: a page of the team's sessions reads their links, targets, repositories
// and names once for all, and per owner only what that owner may open.
func TestTeamSessions_MoreComputersCostNoMoreStatements(t *testing.T) {
	t.Parallel()
	counted, st := countedDB(t)
	c, db := privacyCastOver(t, counted)
	_, err := db.ExecContext(t.Context(), `
INSERT INTO projects (id, name, workspace_id, position, created_at, updated_at) VALUES ('p-shop', 'Shop', 'workspace-default', 8, 1, 1);
INSERT INTO project_repos (project_id, owner, name, added_at) VALUES ('p-shop', 'acme', 'shop', 1);
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at)
VALUES ('project', 'p-shop', 'person', 'u-alice', '["projects:open"]', '[]', 1, 1), ('project', 'p-shop', 'person', 'u-carol', '["projects:open"]', '[]', 1, 1)`)
	require.NoError(t, err)
	st.CountOnly()
	show := func(owner, id string) {
		_, err := db.ExecContext(t.Context(), `INSERT INTO pairing_computers (id, user_id, name, server_url, bearer_token, token_expires_at, harness_version, kind, show_sessions, facts_at, facts, created_at, updated_at)
VALUES (?, ?, ?, '', '', 0, '', 't3code-v2', 1, 1, '{"projects":[{"id":"t3-shop","repository":"github.com/acme/shop"}]}', 1, 1)`, id, owner, id)
		require.NoError(t, err)
		c.svc.pairingSvc.PublishPresence(owner, id, "connected")
		c.svc.pairingSvc.NoteSession(owner, id, harness.SessionUpdate{SessionID: "s-" + id, Working: true, Row: harness.SessionRow{RootID: "s-" + id, ByPerson: true, Title: id, ProjectID: "t3-shop"}})
	}
	cost := func(listed int) int64 {
		ctx := testutil.Counted(as("u-bob"))
		st.Reset()
		team, err := c.svc.pairingSvc.TeamSessions(ctx)
		require.NoError(t, err)
		require.Len(t, team, listed)
		return st.Count()
	}
	show("u-alice", "c-0")
	one := cost(1)
	for i := range 11 {
		show("u-alice", fmt.Sprintf("c-%d", i+1))
	}
	assert.Equal(t, one, cost(12), "twelve computers of one person")
	show("u-carol", "c-carol")
	assert.LessOrEqual(t, cost(13)-one, int64(4), "another person's access")
	assert.LessOrEqual(t, one, int64(14))
}
