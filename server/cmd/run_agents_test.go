package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// guestClient is a harness client whose computer gives each run an instance of its own, recording the token it got.
type guestClient struct {
	harness.Client
	token  string
	closed []string
	refuse error
}

var _ harness.GuestInstances = (*guestClient)(nil)

func (g *guestClient) OpenGuest(_ context.Context, _ harness.Session, base, _, token, _ string, _ harness.Hook) (string, error) {
	if g.refuse != nil {
		return "", g.refuse
	}
	g.token = token
	return "nexul-guest-" + base, nil
}

func (g *guestClient) CloseGuest(_ context.Context, _ harness.Session, id string) error {
	g.closed = append(g.closed, id)
	return nil
}

func (c sharingCast) openGuestRun(t *testing.T, userID string, client *guestClient) (*harness.Target, func(context.Context), error) {
	t.Helper()
	return c.openRun(t, userID, client, mcptool.ToolsetFull)
}

func (c sharingCast) openRun(t *testing.T, userID string, client *guestClient, toolset mcptool.Toolset) (*harness.Target, func(context.Context), error) {
	t.Helper()
	_, err := c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	computer, err := c.store.Pairing.GetComputer(t.Context(), "u-alice", c.laptop)
	require.NoError(t, err)
	target := &harness.Target{Provider: "claudeAgent"}
	closeRun, err := c.svc.pairingSvc.OpenGuestRun(as(userID), userID, *computer, client, target, toolset)
	return target, closeRun, err
}

func TestRunAgents_RunTokenIsTheStartersAndExpires(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	code, body := c.share(t, c.alice, `"user_ids":["u-dave"],"actions":["computers:run_agents"],"state":"allow"`)
	require.Equal(t, http.StatusOK, code, body)
	client := &guestClient{}

	target, closeRun, err := c.openGuestRun(t, "u-dave", client)
	require.NoError(t, err)

	assert.Equal(t, "nexul-guest-claudeAgent", target.Provider, "the turn runs on the run's own instance")
	assert.Contains(t, callToolResult(t, c.h, client.token, "account_get", `{}`), `\"login\":\"dave\"`, "the agent acts as the starter")

	closeRun(t.Context())
	assert.Equal(t, []string{"nexul-guest-claudeAgent"}, client.closed)
	rec := callAPI(t, c.h, http.MethodGet, "/api/auth/me", client.token, "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "the token stops working when the run ends")
}

func TestRunAgents_NeedsThePermission(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	code, body := c.share(t, c.alice, `"user_ids":["u-dave"],"actions":["computers:see","computers:run_commands"],"state":"allow"`)
	require.Equal(t, http.StatusOK, code, body)

	_, _, err := c.openGuestRun(t, "u-dave", &guestClient{})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "See and Run commands without Run agents start no agent")
	_, _, err = c.openGuestRun(t, "u-bob", &guestClient{})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a workspace Owner no rule names")
}

func TestRunAgents_AnOwnersOwnRunIsLeftAsItIs(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	client := &guestClient{}

	target, closeRun, err := c.openGuestRun(t, "u-alice", client)

	require.NoError(t, err)
	closeRun(t.Context())
	assert.Equal(t, "claudeAgent", target.Provider)
	assert.Empty(t, client.token, "no token is minted for the owner")
}

// lastingClient is a harness client whose computer keeps one copy of a provider for runs on tokens of their own.
type lastingClient struct{ harness.Client }

func (lastingClient) ListProviders(context.Context, harness.Session) ([]harness.Provider, error) {
	return []harness.Provider{{ID: "claudeAgent", Driver: harness.DriverClaude}}, nil
}

func (lastingClient) OpenRuled(_ context.Context, _ harness.Session, base string, _ harness.Hook, _ harness.RunMCP, _ bool) (string, error) {
	return "nexul-rules-" + base, nil
}

func (lastingClient) RetireRuled(context.Context, harness.Session) error { return nil }

// keptTokens is a computer's runner as pairing sees it, by session.
type keptTokens map[string]string

func (keptTokens) TokenHelper(_ context.Context, _, mcpURL string) (harness.RunMCP, error) {
	return harness.RunMCP{URL: mcpURL, HeadersHelper: "helper"}, nil
}

func (k keptTokens) PutRunToken(_ context.Context, _, session string, token pairing.RunToken, _ []string) error {
	k[session] = token.Value
	return nil
}

func (keptTokens) KeepRunTokens(context.Context, string, []string) error { return nil }

func (keptTokens) KeepsRunTokens(string) bool { return true }

// TestRunAgents_AFullPlayRunOnItsStartersComputerIsNamedInTheAuditLog: its rows say run, computer and trail, the person's own
// agent there still says computer, and the token goes with the run, not with its turn or a restart (ADR 0606).
func TestRunAgents_AFullPlayRunOnItsStartersComputerIsNamedInTheAuditLog(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	kept := keptTokens{}
	svc := pairing.NewService(pairing.Config{Repo: c.store.Pairing, Instance: dnsSettingsAdapter{c.store.Settings}, RunTokens: pairingMCPTokens{auth: c.svc.authSvc}, TokenKeeper: kept})
	own, _, err := c.svc.authSvc.MintComputerPAT(t.Context(), "u-alice", c.laptop, "Laptop")
	require.NoError(t, err)
	require.NoError(t, c.store.Access.Set(t.Context(), "project", "project-general", "u-alice", grant("projects:open", "tickets:write"), nil))
	_, err = c.db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, conversation_id, starter_id, via, harness_session_id, state, started_at, activity, computer_id)
VALUES ('tr-1', 'workspace-default', 'p1', 'Implement with AI', 'ticket', 'tk1', '', 'conv-1', 'u-alice', 'button', 'th1', 'running', 1, '[]', ?)`, c.laptop)
	require.NoError(t, err)
	_, err = c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	computer, err := c.store.Pairing.GetComputer(t.Context(), "u-alice", c.laptop)
	require.NoError(t, err)
	before := ids.New()
	target := &harness.Target{Provider: "claudeAgent"}
	closeRun, err := svc.OpenGuestRun(identity.WithTrail(as("u-alice"), "tr-1"), "u-alice", *computer, lastingClient{}, target, mcptool.ToolsetFull)
	require.NoError(t, err)
	require.NoError(t, target.Hold(t.Context(), "th1"))
	closeRun(t.Context())
	end := endRunTokens(svc, c.store.PlayTrails)
	finished := func(id string) eventbus.Event {
		return eventbus.Event{ID: id, Topic: plays.TopicRunFinished, Payload: []byte(`{"trail_id":"tr-1"}`)}
	}
	require.NoError(t, end(t.Context(), finished(before)), "an end heard late, of a run that goes again")

	_, err = c.svc.authSvc.RevokeRunPATs(t.Context(), runGoesOn(c.store))
	require.NoError(t, err)
	for _, token := range []string{kept["th1"], own} {
		callTool(t, c.h, token, "ticket_create", `{"project_id":"project-general","title":"Login times out"}`)
	}
	for thread, want := range map[string]bool{"th1": true, "th-other": false} {
		on, err := c.store.PATs.RunOnThread(t.Context(), c.laptop, thread)
		require.NoError(t, err)
		assert.Equal(t, want, on, thread)
	}
	rows, err := c.db.Query(`SELECT via, via_computer_id, COALESCE(via_trail_id, '') FROM audit_log WHERE action = 'mcp ticket_create' ORDER BY rowid`)
	require.NoError(t, err)
	defer rows.Close() //nolint:errcheck // a close error says nothing about what the test checks
	var got [][3]string
	for rows.Next() {
		var r [3]string
		require.NoError(t, rows.Scan(&r[0], &r[1], &r[2]))
		got = append(got, r)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, [][3]string{{"run", c.laptop, "tr-1"}, {"computer", c.laptop, ""}}, got)

	require.NoError(t, end(t.Context(), finished(ids.New())), "even one reopened for a moment for news that was old")
	assert.Equal(t, http.StatusUnauthorized, mcpStatus(t, c.h, kept["th1"]).Code, "the token ends with the run")
	assert.Equal(t, http.StatusOK, mcpStatus(t, c.h, own).Code)
	_, err = c.db.Exec(`UPDATE play_trails SET state = 'done', ended_at = 2 WHERE id = 'tr-1'`)
	require.NoError(t, err)
	on, err := c.store.PATs.RunOnThread(t.Context(), c.laptop, "th1")
	require.NoError(t, err)
	assert.False(t, on, "the thread is the person's again")
}

// A narrowed play run on its starter's own computer reaches Nexul on a token of its own, which lists and runs only its
// toolset's tools, opens nothing outside MCP, and ends with the run (ADR 0228).
func TestRunAgents_ANarrowedRunIsHeldToItsToolset(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	client := &guestClient{}

	target, closeRun, err := c.openRun(t, "u-alice", client, mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)

	assert.Equal(t, "nexul-guest-claudeAgent", target.Provider, "the run gets an instance of its own")
	listed := mcpStatus(t, c.h, client.token)
	require.Equal(t, http.StatusOK, listed.Code, listed.Body.String())
	assert.Contains(t, listed.Body.String(), `"name":"ticket_update"`)
	assert.NotContains(t, listed.Body.String(), `"name":"stack_deploy"`, "a tool outside the toolset is not listed")
	assert.Contains(t, sendToolCall(c.h, client.token, "stack_deploy", `{"id":"s1"}`).Body.String(), `unknown tool \"stack_deploy\"`, "nor run")
	assert.Equal(t, http.StatusUnauthorized, callAPI(t, c.h, http.MethodGet, "/api/auth/me", client.token, "").Code, "the token holds only MCP")

	closeRun(t.Context())
	assert.Equal(t, http.StatusUnauthorized, mcpStatus(t, c.h, client.token).Code, "the token ends with the run")
}

// A narrowed run its own computer cannot open is refused with the way out named, never widened to every tool.
func TestRunAgents_ANarrowedRunItsComputerCannotOpenNamesTheWayOut(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	client := &guestClient{refuse: fmt.Errorf("%w: a run on a token of its own takes Claude or Codex, not cursor", apperrs.ErrConflict)}

	_, _, err := c.openRun(t, "u-alice", client, mcptool.ToolsetTicketsDocs)

	require.ErrorIs(t, err, apperrs.ErrConflict, "refused, not run on the computer's own full instance")
	assert.True(t, strings.HasSuffix(err.Error(), "or set this play's Nexul tools to Every tool"), err.Error())
}

// A run whose process stopped before its end keeps no live token: startup revokes every run token, and only those
// (ADR 0228).
func TestRunAgents_StartupRevokesTheRunTokensALostProcessLeft(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	client := &guestClient{}
	_, _, err := c.openRun(t, "u-alice", client, mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodPost, "/api/auth/tokens", c.alice, `{"name":"Laptop"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	personal := decodeBody[map[string]any](t, rec)["token"].(string)

	revoked, err := c.svc.authSvc.RevokeRunPATs(t.Context(), runGoesOn(c.store))

	require.NoError(t, err)
	assert.Equal(t, 1, revoked)
	assert.Equal(t, http.StatusUnauthorized, mcpStatus(t, c.h, client.token).Code, "the run's token is gone")
	assert.Equal(t, http.StatusOK, mcpStatus(t, c.h, personal).Code, "a person's own token stays")
}

func TestRunAgents_DoesNotShowTheOwnerTheTranscript(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	_, err := c.db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, conversation_id, starter_id, via, harness_session_id, state, started_at, ended_at, activity, computer_id)
VALUES ('tr-dave', 'workspace-default', 'p1', 'Implement with AI', 'ticket', 'tk1', '', 'conv-1', 'u-dave', 'button', 'th1', 'done', 1, 1, '[{"summary":"read the private notes file"}]', ?),
       ('tr-alice', 'workspace-default', 'p1', 'Implement with AI', 'ticket', 'tk2', '', 'conv-2', 'u-alice', 'button', 'th2', 'done', 2, 2, '[]', ?)`, c.laptop, c.laptop)
	require.NoError(t, err)

	rec := callAPI(t, c.h, http.MethodGet, "/api/pairing/computers/"+c.laptop+"/shared-runs", c.alice, "")

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"trail_id":"tr-dave"`)
	assert.Contains(t, rec.Body.String(), `"starter_name":"dave"`)
	assert.NotContains(t, rec.Body.String(), "tr-alice", "the owner's own runs are not in it")
	assert.NotContains(t, rec.Body.String(), "private notes", "never what the run did")
	assert.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodGet, "/api/pairing/computers/"+c.laptop+"/shared-runs", c.dave, "").Code)
}
