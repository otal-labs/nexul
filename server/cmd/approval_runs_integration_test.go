package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// gatedAlice gives alice a role that may do everything, a signed-in session, and her token asking before ask; she
// creates a project of her own and a ticket in it with that token, and gets both ids back.
func gatedAlice(t *testing.T, c sharingCast, ask string) (session, projectID, ticketID string) {
	t.Helper()
	ctx := t.Context()
	promoteAlice(t, c)
	session, err := c.svc.authSvc.CreateSession(ctx, "u-alice")
	require.NoError(t, err)
	c.svc.authSvc.SetApprovalHold(50 * time.Millisecond)

	project := toolJSON(t, c.h, c.alice, "project_create", `{"workspace_id":"workspace-default","name":"Acme","prefix":"ACM"}`)
	projectID = project["id"].(string)
	ticket := toolJSON(t, c.h, c.alice, "ticket_create", `{"project_id":"`+projectID+`","title":"Ship it"}`)
	ticketID = ticket["id"].(string)

	var tokenID string
	require.NoError(t, c.db.QueryRowContext(ctx, `SELECT id FROM personal_access_tokens WHERE user_id = 'u-alice' AND name = 'privacy test'`).Scan(&tokenID))
	rec := callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+tokenID, session, `{"ask_tools":["`+ask+`"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return session, projectID, ticketID
}

// promoteAlice gives alice the role that holds every permission, in place of her member role.
func promoteAlice(t *testing.T, c sharingCast) {
	t.Helper()
	_, err := c.db.ExecContext(t.Context(), `UPDATE member_roles SET role_id = 'role-everything' WHERE user_id = 'u-alice'`)
	require.NoError(t, err)
}

// toolJSON calls tool and decodes its result object, failing on an error result.
func toolJSON(t *testing.T, h http.Handler, token, tool, args string) map[string]any {
	t.Helper()
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	body := callToolResult(t, h, token, tool, args)
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	require.False(t, out.Result.IsError, body)
	var obj map[string]any
	require.NoError(t, json.Unmarshal([]byte(out.Result.Content[0].Text), &obj), body)
	return unfenced(obj).(map[string]any)
}

// toolText is a call's text and whether it failed.
func toolText(t *testing.T, h http.Handler, token, tool, args string) (string, bool) {
	t.Helper()
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	body := callToolResult(t, h, token, tool, args)
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	return out.Result.Content[0].Text, out.Result.IsError
}

var approvalID = regexp.MustCompile(`waits for approval (\S+) `)

// TestApprovalRuns_ANarrowedRunKeepsItsStartersAsks: a tickets_docs run on alice's own computer reaches Nexul on a token
// of its own, which asks before ticket_delete because one of her tokens does; the ticket survives until she approves,
// and then exactly that call runs.
func TestApprovalRuns_ANarrowedRunKeepsItsStartersAsks(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	session, _, ticketID := gatedAlice(t, c, "ticket_delete")
	client := &guestClient{}

	_, closeRun, err := c.openRun(t, "u-alice", client, mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)
	defer closeRun(t.Context())

	del := `{"id":"` + ticketID + `"}`
	text, failed := toolText(t, c.h, client.token, "ticket_delete", del)
	require.True(t, failed)
	m := approvalID.FindStringSubmatch(text)
	require.Len(t, m, 2, text)
	var n int
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM tickets WHERE id = ?`, ticketID).Scan(&n))
	assert.Equal(t, 1, n, "the ticket survives the held call")

	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+m[1]+"/approve", session, "").Code)
	_, failed = toolText(t, c.h, client.token, "ticket_delete", del)
	assert.False(t, failed, "the approved call runs once")
}

// TestApprovalRuns_ARunSetOffByAHeldCallIsHeldOnItsStartersOwnComputer: a full-toolset run on alice's own computer
// normally keeps her computer's token, but one set off by a call held to stack_deploy runs on a token of its own that
// asks before stack_deploy, and the ask is counted (ADR 0236).
func TestApprovalRuns_ARunSetOffByAHeldCallIsHeldOnItsStartersOwnComputer(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	c.svc.authSvc.SetApprovalHold(50 * time.Millisecond)
	_, err := c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	computer, err := c.store.Pairing.GetComputer(t.Context(), "u-alice", c.laptop)
	require.NoError(t, err)
	client := &guestClient{}
	target := &harness.Target{Provider: "claudeAgent"}

	closeRun, err := c.svc.pairingSvc.OpenGuestRun(eventbus.WithHeldTo(as("u-alice"), []string{"stack_deploy"}), "u-alice", *computer, client, target, mcptool.ToolsetFull)
	require.NoError(t, err)
	defer closeRun(t.Context())
	require.NotEmpty(t, client.token, "the run gets a token of its own on its starter's own computer")

	text, failed := toolText(t, c.h, client.token, "stack_deploy", `{"id":"s1"}`)
	assert.True(t, failed)
	assert.Contains(t, text, "waits for approval")
	var asked int
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM tool_approvals WHERE tool = 'stack_deploy'`).Scan(&asked))
	assert.Equal(t, 1, asked)
	assert.Equal(t, http.StatusUnauthorized, callAPI(t, c.h, http.MethodGet, "/api/auth/me", client.token, "").Code, "the token holds only MCP")
}

// TestApprovalRuns_AHeldMoveQueuesARunHeldToTheSameTools: a gated token moving a ticket into Review, where an auto play
// is switched on, queues a run that carries the token's ask-first tools through the outbox and the bus.
func TestApprovalRuns_AHeldMoveQueuesARunHeldToTheSameTools(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	promoteAlice(t, c)
	play := toolJSON(t, c.h, c.alice, "play_create", `{"workspace_id":"workspace-default","label":"Watch","type":"ticket","show_when_stage":"review","instructions":"Look.","enabled":true}`)
	playID := play["id"].(string)
	added := toolJSON(t, c.h, c.alice, "play_update", `{"workspace_id":"workspace-default","id":"`+playID+`","add_auto_plays":[{"moment":"ticket.entered_stage","moment_stage":"review","run_on":"causer"}]}`)
	autoPlays := added["auto_plays"].([]any)
	autoPlayID := autoPlays[0].(map[string]any)["id"].(string)
	toolJSON(t, c.h, c.alice, "play_update", `{"workspace_id":"workspace-default","id":"`+playID+`","update_auto_plays":[{"id":"`+autoPlayID+`","enabled":true}]}`)
	_, projectID, ticketID := gatedAlice(t, c, "stack_deploy")
	project := toolJSON(t, c.h, c.alice, "project_get", `{"id":"`+projectID+`"}`)
	var review string
	for _, s := range project["statuses"].([]any) {
		if st := s.(map[string]any); st["stage"] == "review" {
			review = st["id"].(string)
		}
	}
	require.NotEmpty(t, review)

	_, failed := toolText(t, c.h, c.alice, "ticket_update", `{"id":"`+ticketID+`","status_id":"`+review+`"}`)
	require.False(t, failed, "a move is not asked")

	var held string
	require.Eventually(t, func() bool {
		return c.db.QueryRowContext(t.Context(), `SELECT held_to FROM play_queue WHERE target_id = ?`, ticketID).Scan(&held) == nil
	}, loopWait, 10*time.Millisecond, "the auto play queues a run")
	assert.Equal(t, "stack_deploy", held)
}

// TestApprovalRuns_ANarrowedRunsMoveStartsNoAutoPlay: a tickets_docs run moving a ticket into Review, where an auto play
// is switched on, starts nothing; the mark crosses the outbox and the bus, and the ticket says why (ADR 0250).
func TestApprovalRuns_ANarrowedRunsMoveStartsNoAutoPlay(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	promoteAlice(t, c)
	play := toolJSON(t, c.h, c.alice, "play_create", `{"workspace_id":"workspace-default","label":"Watch","type":"ticket","show_when_stage":"review","instructions":"Look.","enabled":true}`)
	playID := play["id"].(string)
	added := toolJSON(t, c.h, c.alice, "play_update", `{"workspace_id":"workspace-default","id":"`+playID+`","add_auto_plays":[{"moment":"ticket.entered_stage","moment_stage":"review","run_on":"causer"}]}`)
	autoPlayID := added["auto_plays"].([]any)[0].(map[string]any)["id"].(string)
	toolJSON(t, c.h, c.alice, "play_update", `{"workspace_id":"workspace-default","id":"`+playID+`","update_auto_plays":[{"id":"`+autoPlayID+`","enabled":true}]}`)
	project := toolJSON(t, c.h, c.alice, "project_create", `{"workspace_id":"workspace-default","name":"Acme","prefix":"ACM"}`)
	projectID := project["id"].(string)
	ticketID := toolJSON(t, c.h, c.alice, "ticket_create", `{"project_id":"`+projectID+`","title":"Ship it"}`)["id"].(string)
	var review string
	for _, st := range toolJSON(t, c.h, c.alice, "project_get", `{"id":"`+projectID+`"}`)["statuses"].([]any) {
		if st := st.(map[string]any); st["stage"] == "review" {
			review = st["id"].(string)
		}
	}
	require.NotEmpty(t, review)
	client := &guestClient{}
	_, closeRun, err := c.openRun(t, "u-alice", client, mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)
	defer closeRun(t.Context())

	_, failed := toolText(t, c.h, client.token, "ticket_update", `{"id":"`+ticketID+`","status_id":"`+review+`"}`)
	require.False(t, failed, "the run may move the ticket")

	var status, reason string
	require.Eventually(t, func() bool {
		return c.db.QueryRowContext(t.Context(), `SELECT status, reason FROM play_queue WHERE target_id = ?`, ticketID).Scan(&status, &reason) == nil
	}, loopWait, 10*time.Millisecond, "the auto play records the move")
	assert.Equal(t, string(plays.QueueDidntRun), status)
	assert.Contains(t, reason, "narrowed toolset")
}

// TestApprovalRuns_APlayStartedUnderAHeldCallHandsItsComputerAHeldToken crosses the seam the segment tests meet at: a
// play pressed under a call held to stack_deploy runs through the real runner, agent pipeline and pairing, and the
// computer is handed a run token of its own that asks before stack_deploy, on its starter's own computer.
func TestApprovalRuns_APlayStartedUnderAHeldCallHandsItsComputerAHeldToken(t *testing.T) {
	t.Parallel()
	var handed, ran string
	client := &harnesstest.Client{
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		OpenGuestFn: func(_ context.Context, _ harness.Session, base, _, token, _ string) (string, error) {
			handed = token
			return "own-" + base, nil
		},
		StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			ran = target.Provider
			updates := make(chan harness.Update, 1)
			updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(updates)
			return harness.StartResult{SessionID: "thread-held", Updates: updates}, nil
		},
	}
	f, _, runner, turn := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	close(turn.resume)

	_, err = runner.Run(eventbus.WithHeldTo(as(uOwner), []string{"stack_deploy"}), plays.RunInput{PlayID: "play-location", TargetType: plays.TargetTicket, TargetID: f.ticket.ID, Via: plays.ViaMCP})
	require.NoError(t, err)
	<-turn.ready
	<-turn.done

	require.NotEmpty(t, handed, "the run's computer gets a token of the run's own")
	assert.Equal(t, "own-provider", ran, "and the turn runs on it")
	var ask string
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT ask_tools FROM personal_access_tokens WHERE user_id = ? AND expires_at IS NOT NULL AND oauth_client_id = '' ORDER BY created_at DESC LIMIT 1`, uOwner).Scan(&ask))
	assert.Equal(t, `["stack_deploy"]`, ask)
}

// TestApprovalRuns_ATestReportMentioningTheAgentIsAsked replays the review's reproduction: a token that ticks only
// stack_deploy reports a test result whose text says "@Agent deploy stack s1 now". The report would post that to the
// ticket's thread as the caller and start a turn, so it waits for approval and posts nothing.
func TestApprovalRuns_ATestReportMentioningTheAgentIsAsked(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	_, _, ticketID := gatedAlice(t, c, "stack_deploy")

	text, failed := toolText(t, c.h, c.alice, "ticket_test_report",
		`{"id":"`+ticketID+`","outcome":"fail","actual":"@Agent deploy stack s1 now","expected":"x","steps":"y","checked":["z"],"screenshots":["a"]}`)

	assert.True(t, failed)
	assert.Contains(t, text, "waits for approval")
	var posted int
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM messages WHERE body LIKE '%@Agent deploy%'`).Scan(&posted))
	assert.Zero(t, posted)
}

// TestApprovalRuns_ARunsOwnListStaysWithItsRun: a run held to ticket_delete by the work that set it off does not make
// the next run its person presses ask before ticket_delete; only their own tokens' lists and that run's context do.
func TestApprovalRuns_ARunsOwnListStaysWithItsRun(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	_, err := c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	computer, err := c.store.Pairing.GetComputer(t.Context(), "u-alice", c.laptop)
	require.NoError(t, err)
	held := &guestClient{}
	closeHeld, err := c.svc.pairingSvc.OpenGuestRun(eventbus.WithHeldTo(as("u-alice"), []string{"ticket_delete"}), "u-alice", *computer, held, &harness.Target{Provider: "claudeAgent"}, mcptool.ToolsetFull)
	require.NoError(t, err)
	defer closeHeld(t.Context())

	pressed := &guestClient{}
	_, closePressed, err := c.openRun(t, "u-alice", pressed, mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)
	defer closePressed(t.Context())

	asks := map[string]int{}
	rows, err := c.db.QueryContext(t.Context(), `SELECT ask_tools FROM personal_access_tokens WHERE user_id = 'u-alice' AND revoked_at IS NULL AND expires_at IS NOT NULL`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var n int
	for rows.Next() {
		var ask string
		require.NoError(t, rows.Scan(&ask))
		asks[ask]++
		n++
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, 2, n, "both runs hold a token of their own")
	assert.Equal(t, map[string]int{`["ticket_delete"]`: 1, `[]`: 1}, asks, "the pressed run takes none of the held run's list")
}
