package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// connectByHand dials the automation behind token in as code that asks for a pull request link and a channel, and answers
// each run by hand with frames until the test ends.
func connectByHand(t *testing.T, h http.Handler, token string, frames ...automations.Frame) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/automations?token="+token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "Review", RunInputs: []byte(
		`{"type":"object","required":["pr"],"properties":{"pr":{"type":"string"},"channel":{"type":"string","format":"channel"}}}`)}))
	var hello automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &hello))
	require.Equal(t, automations.FrameHello, hello.Type)
	go func() {
		for {
			var f automations.Frame
			if wsjson.Read(t.Context(), conn, &f) != nil {
				return
			}
			if f.Type != automations.FrameRun {
				continue
			}
			for _, answer := range frames {
				answer.RunID = f.RunID
				_ = wsjson.Write(t.Context(), conn, answer) //nolint:errcheck // the caller sees a run cut off
			}
		}
	}()
}

// TestAutomationByHand_TakesItsOwnPermissionAndOnlyWhatItsCallerSees: a role that edits automations may not run one until it is
// given automations:run, and a run by hand takes no channel its caller can't see.
func TestAutomationByHand_TakesItsOwnPermissionAndOnlyWhatItsCallerSees(t *testing.T) {
	t.Parallel()
	c, db := newPrivacyCast(t)
	made, token, err := c.svc.automationsSvc.Create(as("u-bob"), "u-bob", "workspace-default", "Review", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as("u-bob"), "u-bob", made.ID, true)
	require.NoError(t, err)
	connectByHand(t, c.h, token, automations.Frame{Type: automations.FrameRunFinished, Outcome: automations.OutcomeSuccess})
	private, err := c.svc.chatSvc.CreatePrivateChannel(as("u-bob"), "workspace-default", "u-bob", "secret", chat.KindChannel, nil)
	require.NoError(t, err)
	session, err := c.svc.authSvc.CreateSession(t.Context(), "u-alice")
	require.NoError(t, err)
	hold := func(actions string) {
		_, err := db.ExecContext(t.Context(), `UPDATE roles SET permissions = ? WHERE id = 'role-member'`, actions)
		require.NoError(t, err)
	}
	run := func(body string) *httptest.ResponseRecorder {
		return callAPI(t, c.h, http.MethodPost, "/api/automations/"+made.ID+"/run", session, body)
	}

	hold(`["automations:read","automations:write"]`)
	assert.Equal(t, http.StatusForbidden, run(`{"inputs":{"pr":"x"}}`).Code)

	hold(`["automations:read","automations:run","chat:read","channels:read"]`)
	rec := run(`{"inputs":{"pr":"x"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"started_by":"u-alice"`)
	rec = run(`{"inputs":{"pr":"x","channel":"` + private.ID + `"}}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "channel: ")
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPatch, "/api/automations/"+made.ID+"/enabled", session, `{"enabled":false}`).Code, "running it is no say in it")
}

// TestAutomationByHand_AGatedTokenAsksFirst: a token with any ask-first tool waits for its person before it runs one.
func TestAutomationByHand_AGatedTokenAsksFirst(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	gatedAlice(t, c, "ticket_delete")
	made, token, err := c.svc.automationsSvc.Create(as("u-alice"), "u-alice", "workspace-default", "Review", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as("u-alice"), "u-alice", made.ID, true)
	require.NoError(t, err)
	connectByHand(t, c.h, token)

	text, _ := toolText(t, c.h, c.alice, "automation_run", `{"id":"`+made.ID+`","inputs":{"pr":"x"}}`)

	assert.Contains(t, strings.ToLower(text), "approv")
	runs, err := c.store.AutomationRuns.ListByAutomation(t.Context(), made.ID, 10)
	require.NoError(t, err)
	assert.Empty(t, runs)
}

// TestAutomationByHand_AnAgentReadsWhatTheCodeWroteFenced: the code can print a stranger's text, so all of it comes back as
// output to read.
func TestAutomationByHand_AnAgentReadsWhatTheCodeWroteFenced(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	made, token, err := c.svc.automationsSvc.Create(as("u-bob"), "u-bob", "workspace-default", "Review", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as("u-bob"), "u-bob", made.ID, true)
	require.NoError(t, err)
	connectByHand(t, c.h, token,
		automations.Frame{Type: automations.FrameRunLog, Log: outside("hand.logs")},
		automations.Frame{Type: automations.FrameStepFinished, Name: "read", Outcome: automations.OutcomeSuccess, Payload: []byte(`"` + outside("hand.result") + `"`)},
		automations.Frame{Type: automations.FrameStepFinished, Name: "post", Outcome: automations.OutcomeFailure, Error: outside("hand.step")},
		automations.Frame{Type: automations.FrameRunCrashed, Error: outside("hand.error")})

	body := callToolResult(t, c.h, c.owner, "automation_run", `{"id":"`+made.ID+`","inputs":{"pr":"x"}}`)

	for _, where := range []string{"hand.logs", "hand.result", "hand.step", "hand.error"} {
		requireFenced(t, body, where)
	}
}

// TestAutomationByHand_FindsTheTicketsOfAPullRequest is the walk the guide gives a handler that was handed only a link: with
// repos:read and tickets:read its token reads which tickets the pull request is linked to, for ctx.runPlay.
func TestAutomationByHand_FindsTheTicketsOfAPullRequest(t *testing.T) {
	t.Parallel()
	c, g := newConsentCast(t), newStubGitea(t)
	_, err := c.f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	require.NoError(t, c.f.store.PrivateNetwork.SetPrivateTargets(t.Context(), true, uOwner, time.Now()))
	connectHost(t, c.f, g)
	owner := "acme@" + g.key()
	require.NoError(t, c.f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, owner, "widgets", "", workspace.RepoRoleApp))
	require.NoError(t, c.f.store.Tickets.LinkPR(t.Context(), c.f.ticket.ID, tickets.PRRef{Owner: owner, Repo: "widgets", Number: 7}, tickets.PRStateOpen))
	made, token, err := c.f.svc.automationsSvc.Create(signedIn(uOwner), uOwner, wsDefault, "Review", []string{"repos:read", "tickets:read", "plays:run"})
	require.NoError(t, err)
	_, err = c.f.svc.automationsSvc.SetEnabled(signedIn(uOwner), uOwner, made.ID, true)
	require.NoError(t, err)

	rec := c.doWith(t, token, http.MethodGet, "/api/repos/"+url.PathEscape(owner)+"/widgets/change-context?pr=7", "")

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"id":"`+c.f.ticket.ID+`"`)
}
